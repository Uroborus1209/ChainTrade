package main

import (
	"errors"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// updateDraftOrder 由订单所属出口商修改草稿合同业务数据。
// 修改草稿只增加修订号，不生成或覆盖正式合同版本。
func (c *CrossBorderTradeContract) updateDraftOrder() protogo.Response {
	var req UpdateDraftOrderRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleExporter); err != nil {
		return sdk.Error(err.Error())
	}

	ctx, err := newIdempotencyContext(
		caller, req.RequestID, "UpdateDraftOrder", req.OrderID, req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	previous, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if replay {
		return sdk.Success(previous)
	}

	if err := validateWriteRequest(req.OrderWriteRequest); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateOrderBusinessData(req.OrderBusinessData); err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderExporter(caller, order); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkRevision(order, req.ExpectedRevision); err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderStatus(order, OrderStatusDraft); err != nil {
		return sdk.Error(err.Error())
	}
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}
	if err := ensureNoPendingApplication(order.OrderID); err != nil {
		return sdk.Error(err.Error())
	}

	// 后者允许修改业务数据，但必须保留订单身份字段并验证历史正式版本。
	if order.Version < InitialOrderVersion {
		return sdk.Error(ErrVersionConflict)
	}
	if order.Version > InitialOrderVersion {
		previousVersion, err := validateStoredOrderVersion(order)
		if err != nil {
			return sdk.Error(err.Error())
		}
		if err := validateOrderVersionIdentity(order, previousVersion.OrderData); err != nil {
			return sdk.Error(err.Error())
		}
	}

	if order.OrderBusinessData == req.OrderBusinessData {
		return sdk.Error(ErrOrderDataUnchanged)
	}

	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}
	oldRevision := order.Revision
	if oldRevision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}

	order.OrderBusinessData = req.OrderBusinessData
	order.Revision = oldRevision + 1
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}

	history := &OrderHistory{
		OrderID: order.OrderID, Operation: OperationUpdateDraft,
		OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID,
		OldStatus: OrderStatusDraft, NewStatus: OrderStatusDraft,
		OldVersion: order.Version, NewVersion: order.Version,
		OldRevision: oldRevision, NewRevision: order.Revision,
		RequestID: req.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID,
	}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}

	payload, err := saveIdempotencyResult(
		ctx, buildOrderOperationResult(order, req.RequestID, "", tx), tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}

// proposeOrderAmendment 由订单所属进口商发起正式订单变更申请。
// 申请期间正式合同版本及业务数据保持不变，订单修订号递增以防止并发写入。
func (c *CrossBorderTradeContract) proposeOrderAmendment() protogo.Response {
	var req ProposeOrderAmendmentRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleImporter); err != nil {
		return sdk.Error(err.Error())
	}

	ctx, err := newIdempotencyContext(
		caller, req.RequestID, "ProposeOrderAmendment", req.OrderID, req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	previous, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if replay {
		return sdk.Success(previous)
	}

	if err := validateWriteRequest(req.OrderWriteRequest); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.AmendmentID); err != nil {
		return sdk.Error(err.Error())
	}
	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}
	if err := validateReason(req.Reason, true); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateOrderBusinessData(req.NewOrderData); err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderImporter(caller, order); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkRevision(order, req.ExpectedRevision); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkVersion(order, req.ExpectedVersion); err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderStatus(order, OrderStatusConfirmed); err != nil {
		return sdk.Error(err.Error())
	}
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}
	if err := ensureNoPendingApplication(order.OrderID); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
	}

	if order.OrderBusinessData == req.NewOrderData {
		return sdk.Error(ErrOrderDataUnchanged)
	}

	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}
	oldRevision := order.Revision
	if oldRevision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}

	record := &OrderAmendment{
		AmendmentID: req.AmendmentID, OrderID: order.OrderID,
		OldVersion: order.Version, NewVersion: 0,
		NewOrderData: req.NewOrderData,
		ApplicantID:  caller.IdentityID, Reason: req.Reason,
		Status:    ApplicationStatusPending,
		CreatedAt: tx.Timestamp, CreatedTxID: tx.TxID,
	}
	if err := createOrderAmendment(record); err != nil {
		return sdk.Error(err.Error())
	}
	if err := setPendingAmendment(order.OrderID, record.AmendmentID); err != nil {
		return sdk.Error(err.Error())
	}

	order.Revision = oldRevision + 1
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}

	history := &OrderHistory{
		OrderID: order.OrderID, Operation: OperationProposeAmendment,
		OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID,
		OldStatus: order.Status, NewStatus: order.Status,
		OldVersion: order.Version, NewVersion: order.Version,
		OldRevision: oldRevision, NewRevision: order.Revision,
		RelatedID: record.AmendmentID, Reason: req.Reason,
		RequestID: req.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID,
	}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}

	payload, err := saveIdempotencyResult(
		ctx, buildOrderOperationResult(order, req.RequestID, record.AmendmentID, tx), tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}

// loadReviewableAmendment 校验变更申请、待审核索引及申请方身份。
func loadReviewableAmendment(
	caller *Identity,
	order *TradeOrder,
	amendmentID string,
) (*OrderAmendment, error) {
	if caller == nil || order == nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	record, err := loadOrderAmendment(amendmentID)
	if err != nil {
		return nil, err
	}
	if record.OrderID != order.OrderID {
		return nil, errors.New(ErrStateCorrupted)
	}
	if record.Status != ApplicationStatusPending {
		return nil, errors.New(ErrInvalidAmendmentStatus)
	}
	if caller.IdentityID == record.ApplicantID || record.ApplicantID != order.ImporterID {
		return nil, errors.New(ErrPermissionDenied)
	}
	if _, err := requireIdentityRoleByID(record.ApplicantID, RoleImporter); err != nil {
		return nil, err
	}
	pendingID, exists, err := getPendingAmendment(order.OrderID)
	if err != nil {
		return nil, err
	}
	if !exists || pendingID != amendmentID {
		return nil, errors.New(ErrInvalidAmendmentStatus)
	}
	if record.OldVersion != order.Version || record.NewVersion != 0 {
		return nil, errors.New(ErrVersionConflict)
	}
	if err := validateOrderBusinessData(record.NewOrderData); err != nil {
		return nil, errors.New(ErrStateCorrupted)
	}
	return record, nil
}

// approveOrderAmendment 由订单所属出口商批准进口商提交的正式变更申请。
// 批准时生成新的不可覆盖正式合同版本。
func (c *CrossBorderTradeContract) approveOrderAmendment() protogo.Response {
	return c.reviewOrderAmendment(true)
}

// rejectOrderAmendment 由订单所属出口商拒绝进口商提交的正式变更申请。
// 拒绝时不修改正式合同业务数据，也不生成新版本。
func (c *CrossBorderTradeContract) rejectOrderAmendment() protogo.Response {
	return c.reviewOrderAmendment(false)
}

func (c *CrossBorderTradeContract) reviewOrderAmendment(approve bool) protogo.Response {
	var req ReviewOrderAmendmentRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleExporter); err != nil {
		return sdk.Error(err.Error())
	}

	method := "RejectOrderAmendment"
	if approve {
		method = "ApproveOrderAmendment"
	}
	ctx, err := newIdempotencyContext(
		caller, req.RequestID, method, req.OrderID, req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	previous, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if replay {
		return sdk.Success(previous)
	}

	if err := validateWriteRequest(req.OrderWriteRequest); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.AmendmentID); err != nil {
		return sdk.Error(err.Error())
	}
	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}
	if err := validateReason(req.ReviewReason, !approve); err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderExporter(caller, order); err != nil {
		return sdk.Error(err.Error())
	}
	record, err := loadReviewableAmendment(caller, order, req.AmendmentID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkRevision(order, req.ExpectedRevision); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkVersion(order, req.ExpectedVersion); err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderStatus(order, OrderStatusConfirmed); err != nil {
		return sdk.Error(err.Error())
	}
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
	}

	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}
	oldStatus := order.Status
	oldVersion := order.Version
	oldRevision := order.Revision
	if oldRevision == int64(1<<63-1) || (approve && oldVersion == int64(1<<63-1)) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}

	if approve {
		order.OrderBusinessData = record.NewOrderData
		order.Version = oldVersion + 1
		snapshot := buildOrderSnapshot(order)
		snapshotHash, err := hashJSON(snapshot)
		if err != nil {
			return sdk.Error(err.Error())
		}
		version := &OrderVersion{
			OrderID: order.OrderID, Version: order.Version,
			OrderData: snapshot, OrderDataHash: snapshotHash,
			Operation:  OperationApproveAmendment,
			OperatorID: caller.IdentityID,
			CreatedAt:  tx.Timestamp, TxID: tx.TxID,
		}
		if err := createOrderVersion(version); err != nil {
			return sdk.Error(err.Error())
		}
		record.Status = ApplicationStatusApproved
		record.NewVersion = order.Version
	} else {
		record.Status = ApplicationStatusRejected
		record.NewVersion = 0
	}

	record.ReviewerID = caller.IdentityID
	record.ReviewReason = req.ReviewReason
	record.ReviewedAt = tx.Timestamp
	record.ReviewedTxID = tx.TxID
	if err := saveOrderAmendment(record); err != nil {
		return sdk.Error(err.Error())
	}
	if err := clearPendingAmendment(order.OrderID, record.AmendmentID); err != nil {
		return sdk.Error(err.Error())
	}

	order.Revision = oldRevision + 1
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}

	operation := OperationRejectAmendment
	if approve {
		operation = OperationApproveAmendment
	}
	history := &OrderHistory{
		OrderID: order.OrderID, Operation: operation,
		OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID,
		OldStatus: oldStatus, NewStatus: order.Status,
		OldVersion: oldVersion, NewVersion: order.Version,
		OldRevision: oldRevision, NewRevision: order.Revision,
		RelatedID: record.AmendmentID, Reason: req.ReviewReason,
		RequestID: req.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID,
	}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}

	payload, err := saveIdempotencyResult(
		ctx, buildOrderOperationResult(order, req.RequestID, record.AmendmentID, tx), tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}
