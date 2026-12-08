package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// cancelDraftOrder 由所属出口商直接取消草稿，保留正式版本和索引。
func (c *CrossBorderTradeContract) cancelDraftOrder() protogo.Response {
	var req CancelDraftOrderRequest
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
	ctx, err := newIdempotencyContext(caller, req.RequestID, "CancelDraftOrder", req.OrderID, req)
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
	if err := validateReason(req.Reason, true); err != nil {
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
	if order.Revision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := ensureNoPendingApplication(order.OrderID); err != nil {
		return sdk.Error(err.Error())
	}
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
	order.Status = OrderStatusCancelled
	order.Revision++
	order.CancelledAt = tx.Timestamp
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}
	history := &OrderHistory{OrderID: order.OrderID, Operation: OperationCancelDraft, OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID, OldStatus: OrderStatusDraft, NewStatus: order.Status, OldVersion: order.Version, NewVersion: order.Version, OldRevision: oldRevision, NewRevision: order.Revision, Reason: req.Reason, RequestID: req.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}
	payload, err := saveIdempotencyResult(ctx, buildOrderOperationResult(order, req.RequestID, "", tx), tx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}

// proposeOrderCancellation 由订单所属贸易双方之一发起取消申请。
// 申请期间订单仍为 CONFIRMED，不生成新的正式版本。
func (c *CrossBorderTradeContract) proposeOrderCancellation() protogo.Response {
	var req ProposeOrderCancellationRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleExporter, RoleImporter); err != nil {
		return sdk.Error(err.Error())
	}
	ctx, err := newIdempotencyContext(caller, req.RequestID, "ProposeOrderCancellation", req.OrderID, req)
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
	if err := validateID(req.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}
	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}
	if err := validateReason(req.Reason, true); err != nil {
		return sdk.Error(err.Error())
	}
	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if caller.Role == RoleExporter {
		if err := requireOrderExporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		if err := requireOrderImporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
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
	if order.Revision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := ensureNoPendingApplication(order.OrderID); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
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
	record := &OrderCancellation{CancellationID: req.CancellationID, OrderID: order.OrderID, OrderVersion: order.Version, ApplicantID: caller.IdentityID, Reason: req.Reason, Status: ApplicationStatusPending, CreatedAt: tx.Timestamp, CreatedTxID: tx.TxID}
	if err := createOrderCancellation(record); err != nil {
		return sdk.Error(err.Error())
	}
	if err := setPendingCancellation(order.OrderID, record.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}
	order.Revision++
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}
	history := &OrderHistory{OrderID: order.OrderID, Operation: OperationProposeCancellation, OperatorID: caller.IdentityID, OperatorOrg: caller.OrgID, OldStatus: order.Status, NewStatus: order.Status, OldVersion: order.Version, NewVersion: order.Version, OldRevision: oldRevision, NewRevision: order.Revision, RelatedID: record.CancellationID, Reason: req.Reason, RequestID: req.RequestID, Timestamp: tx.Timestamp, TxID: tx.TxID}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}
	payload, err := saveIdempotencyResult(ctx, buildOrderOperationResult(order, req.RequestID, record.CancellationID, tx), tx)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}

// ==============================
// 批准正式订单取消申请
// ==============================

// approveOrderCancellation 由订单申请方的贸易对方批准取消申请。
// 批准后订单进入 CANCELLED，正式合同版本保持不变。
func (c *CrossBorderTradeContract) approveOrderCancellation() protogo.Response {
	var req ReviewOrderCancellationRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleExporter, RoleImporter); err != nil {
		return sdk.Error(err.Error())
	}

	ctx, err := newIdempotencyContext(
		caller,
		req.RequestID,
		"ApproveOrderCancellation",
		req.OrderID,
		req,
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
	if err := validateID(req.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}
	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}
	if err := validateReason(req.ReviewReason, false); err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}

	// 审核人必须是订单参与方，且必须与申请人属于相反一方。
	if caller.Role == RoleExporter {
		if err := requireOrderExporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		if err := requireOrderImporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
	}

	record, err := loadOrderCancellation(req.CancellationID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if record.OrderID != order.OrderID {
		return sdk.Error(ErrStateCorrupted)
	}
	if record.Status != ApplicationStatusPending {
		return sdk.Error(ErrInvalidCancellationStatus)
	}
	if caller.IdentityID == record.ApplicantID {
		return sdk.Error(ErrPermissionDenied)
	}

	// 申请人必须是该订单另一侧的有效业务身份。
	if caller.Role == RoleExporter {
		if record.ApplicantID != order.ImporterID {
			return sdk.Error(ErrPermissionDenied)
		}
		if _, err := requireIdentityRoleByID(record.ApplicantID, RoleImporter); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		if record.ApplicantID != order.ExporterID {
			return sdk.Error(ErrPermissionDenied)
		}
		if _, err := requireIdentityRoleByID(record.ApplicantID, RoleExporter); err != nil {
			return sdk.Error(err.Error())
		}
	}

	pendingID, exists, err := getPendingCancellation(order.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if !exists || pendingID != req.CancellationID {
		return sdk.Error(ErrInvalidCancellationStatus)
	}

	if err := checkRevision(order, req.ExpectedRevision); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkVersion(order, req.ExpectedVersion); err != nil {
		return sdk.Error(err.Error())
	}
	if record.OrderVersion != order.Version {
		return sdk.Error(ErrVersionConflict)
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
	if oldRevision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}

	record.Status = ApplicationStatusApproved
	record.ReviewerID = caller.IdentityID
	record.ReviewReason = req.ReviewReason
	record.ReviewedAt = tx.Timestamp
	record.ReviewedTxID = tx.TxID
	if err := saveOrderCancellation(record); err != nil {
		return sdk.Error(err.Error())
	}
	if err := clearPendingCancellation(order.OrderID, record.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}

	order.Status = OrderStatusCancelled
	order.Revision = oldRevision + 1
	order.CancelledAt = tx.Timestamp
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}

	history := &OrderHistory{
		OrderID:     order.OrderID,
		Operation:   OperationApproveCancellation,
		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,
		OldStatus:   oldStatus,
		NewStatus:   order.Status,
		OldVersion:  oldVersion,
		NewVersion:  order.Version,
		OldRevision: oldRevision,
		NewRevision: order.Revision,
		RelatedID:   record.CancellationID,
		Reason:      req.ReviewReason,
		RequestID:   req.RequestID,
		Timestamp:   tx.Timestamp,
		TxID:        tx.TxID,
	}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}

	payload, err := saveIdempotencyResult(
		ctx,
		buildOrderOperationResult(order, req.RequestID, record.CancellationID, tx),
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}

// rejectOrderCancellation 由订单申请方的贸易对方拒绝取消申请。
// 拒绝后订单保持 CONFIRMED，正式合同版本保持不变。
func (c *CrossBorderTradeContract) rejectOrderCancellation() protogo.Response {
	var req ReviewOrderCancellationRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireRole(caller, RoleExporter, RoleImporter); err != nil {
		return sdk.Error(err.Error())
	}

	ctx, err := newIdempotencyContext(
		caller,
		req.RequestID,
		"RejectOrderCancellation",
		req.OrderID,
		req,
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
	if err := validateID(req.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}
	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}
	if err := validateReason(req.ReviewReason, true); err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}

	// 审核人必须是订单参与方，且必须与申请人属于相反一方。
	if caller.Role == RoleExporter {
		if err := requireOrderExporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		if err := requireOrderImporter(caller, order); err != nil {
			return sdk.Error(err.Error())
		}
	}

	record, err := loadOrderCancellation(req.CancellationID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if record.OrderID != order.OrderID {
		return sdk.Error(ErrStateCorrupted)
	}
	if record.Status != ApplicationStatusPending {
		return sdk.Error(ErrInvalidCancellationStatus)
	}
	if caller.IdentityID == record.ApplicantID {
		return sdk.Error(ErrPermissionDenied)
	}

	// 申请人必须是该订单另一侧的有效业务身份。
	if caller.Role == RoleExporter {
		if record.ApplicantID != order.ImporterID {
			return sdk.Error(ErrPermissionDenied)
		}
		if _, err := requireIdentityRoleByID(record.ApplicantID, RoleImporter); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		if record.ApplicantID != order.ExporterID {
			return sdk.Error(ErrPermissionDenied)
		}
		if _, err := requireIdentityRoleByID(record.ApplicantID, RoleExporter); err != nil {
			return sdk.Error(err.Error())
		}
	}

	pendingID, exists, err := getPendingCancellation(order.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if !exists || pendingID != req.CancellationID {
		return sdk.Error(ErrInvalidCancellationStatus)
	}

	if err := checkRevision(order, req.ExpectedRevision); err != nil {
		return sdk.Error(err.Error())
	}
	if err := checkVersion(order, req.ExpectedVersion); err != nil {
		return sdk.Error(err.Error())
	}
	if record.OrderVersion != order.Version {
		return sdk.Error(ErrVersionConflict)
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
	if oldRevision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}

	record.Status = ApplicationStatusRejected
	record.ReviewerID = caller.IdentityID
	record.ReviewReason = req.ReviewReason
	record.ReviewedAt = tx.Timestamp
	record.ReviewedTxID = tx.TxID
	if err := saveOrderCancellation(record); err != nil {
		return sdk.Error(err.Error())
	}
	if err := clearPendingCancellation(order.OrderID, record.CancellationID); err != nil {
		return sdk.Error(err.Error())
	}

	order.Revision = oldRevision + 1
	order.UpdatedAt = tx.Timestamp
	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}

	history := &OrderHistory{
		OrderID:     order.OrderID,
		Operation:   OperationRejectCancellation,
		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,
		OldStatus:   oldStatus,
		NewStatus:   order.Status,
		OldVersion:  oldVersion,
		NewVersion:  order.Version,
		OldRevision: oldRevision,
		NewRevision: order.Revision,
		RelatedID:   record.CancellationID,
		Reason:      req.ReviewReason,
		RequestID:   req.RequestID,
		Timestamp:   tx.Timestamp,
		TxID:        tx.TxID,
	}
	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}

	payload, err := saveIdempotencyResult(
		ctx,
		buildOrderOperationResult(order, req.RequestID, record.CancellationID, tx),
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success(payload)
}
