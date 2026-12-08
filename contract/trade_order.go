package main

import (
	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// ==================== 创建贸易订单 ====================

// createTradeOrder 由出口商创建贸易订单草稿。
//
// 创建订单时：
// 1. 出口商身份由链上可信调用者确定。
// 2. 进口商、承运人及银行必须是有效业务身份。
// 3. 订单编号和合同编号必须唯一。
// 4. 初始状态为 DRAFT。
// 5. 初始正式版本为 0，修订号为 1。
// 6. 创建草稿不生成正式合同版本快照。
// 7. 保存订单主记录、索引、操作历史及幂等记录。
func (c *CrossBorderTradeContract) createTradeOrder() protogo.Response {


	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}

	if err := requireRole(caller, RoleExporter); err != nil {
		return sdk.Error(err.Error())
	}


	var req CreateTradeOrderRequest

	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}


	ctx, err := newIdempotencyContext(
		caller,
		req.RequestID,
		"CreateTradeOrder",
		req.OrderID,
		req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	previousResult, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if replay {
		return sdk.Success(previousResult)
	}


	if err := validateCreateOrderRequest(req); err != nil {
		return sdk.Error(err.Error())
	}


	if err := validateOrderParticipants(req); err != nil {
		return sdk.Error(err.Error())
	}


	exists, err := stateExists(
		KeyOrder,
		req.OrderID,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if exists {
		return sdk.Error(ErrOrderAlreadyExists)
	}


	if err := ensureContractNoAvailable(
		req.ContractNo,
	); err != nil {
		return sdk.Error(err.Error())
	}


	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}


	order := &TradeOrder{
		OrderID:    req.OrderID,
		ContractNo: req.ContractNo,

		ExporterID: caller.IdentityID,
		ImporterID: req.ImporterID,
		CarrierID:  req.CarrierID,
		BankID:     req.BankID,

		OrderBusinessData: req.OrderBusinessData,

		Status:   OrderStatusDraft,
		Version:  InitialOrderVersion,
		Revision: InitialOrderRevision,

		LCOpened: false,
		BLIssued: false,

		CreatedAt: tx.Timestamp,
		UpdatedAt: tx.Timestamp,

		SubmittedAt: 0,
		ConfirmedAt: 0,
		CompletedAt: 0,
		CancelledAt: 0,
	}


	if err := createOrder(order); err != nil {
		return sdk.Error(err.Error())
	}


	if err := createOrderIndexes(order); err != nil {
		return sdk.Error(err.Error())
	}


	history := &OrderHistory{
		OrderID: order.OrderID,

		Operation: OperationCreate,

		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,

		OldStatus: "",
		NewStatus: order.Status,

		OldVersion: 0,
		NewVersion: order.Version,

		OldRevision: 0,
		NewRevision: order.Revision,

		RelatedID: "",
		Reason:    "",

		RequestID: req.RequestID,

		Timestamp: tx.Timestamp,
		TxID:      tx.TxID,
	}

	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}


	result := buildOrderOperationResult(
		order,
		req.RequestID,
		"",
		tx,
	)


	payload, err := saveIdempotencyResult(
		ctx,
		result,
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	return sdk.Success(payload)
}

// ==============================
// 正式提交贸易订单
// ==============================

// submitTradeOrder 将草稿订单正式提交，
// 每次提交均生成一份新的不可覆盖的正式合同版本。
// 支持首次提交及被拒绝后的草稿再次提交。
func (c *CrossBorderTradeContract) submitTradeOrder() protogo.Response {


	var req SubmitTradeOrderRequest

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
		caller,
		req.RequestID,
		"SubmitTradeOrder",
		req.OrderID,
		req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	previousResult, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if replay {
		return sdk.Success(previousResult)
	}


	if err := validateWriteRequest(
		req.OrderWriteRequest,
	); err != nil {
		return sdk.Error(err.Error())
	}


	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderExporter(
		caller,
		order,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkRevision(
		order,
		req.ExpectedRevision,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderStatus(
		order,
		OrderStatusDraft,
	); err != nil {
		return sdk.Error(err.Error())
	}

	// 草稿订单不应已经进入后续业务
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}

	// 再次提交时校验历史版本自身及不可修改字段。

	if order.Version < InitialOrderVersion {
		return sdk.Error(ErrVersionConflict)
	}

	if order.Version > InitialOrderVersion {
		previousVersion, err := validateStoredOrderVersion(order)
		if err != nil {
			return sdk.Error(err.Error())
		}

		if err := validateOrderVersionIdentity(
			order,
			previousVersion.OrderData,
		); err != nil {
			return sdk.Error(err.Error())
		}
	}


	if err := validateOrderBusinessData(
		order.OrderBusinessData,
	); err != nil {
		return sdk.Error(err.Error())
	}


	participants := CreateTradeOrderRequest{
		ImporterID: order.ImporterID,
		CarrierID:  order.CarrierID,
		BankID:     order.BankID,
	}

	if err := validateOrderParticipants(
		participants,
	); err != nil {
		return sdk.Error(err.Error())
	}


	tx, err := getTransactionInfo()
	if err != nil {
		return sdk.Error(err.Error())
	}


	oldStatus := order.Status
	oldVersion := order.Version
	oldRevision := order.Revision

	if oldVersion == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}

	if oldRevision == int64(1<<63-1) {
		return sdk.Error(ErrInternal)
	}
	if err := validateOrderHistoryAppend(order.OrderID, oldRevision); err != nil {
		return sdk.Error(err.Error())
	}


	snapshot := buildOrderSnapshot(order)

	snapshotHash, err := hashJSON(snapshot)
	if err != nil {
		return sdk.Error(err.Error())
	}

	version := &OrderVersion{
		OrderID: order.OrderID,
		Version: oldVersion + 1,

		OrderData:     snapshot,
		OrderDataHash: snapshotHash,

		Operation:  OperationSubmit,
		OperatorID: caller.IdentityID,

		CreatedAt: tx.Timestamp,
		TxID:      tx.TxID,
	}


	order.Status = OrderStatusSubmitted
	order.Version = version.Version
	order.Revision = oldRevision + 1

	order.SubmittedAt = tx.Timestamp
	order.UpdatedAt = tx.Timestamp


	if err := createOrderVersion(version); err != nil {
		return sdk.Error(err.Error())
	}


	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}


	history := &OrderHistory{
		OrderID: order.OrderID,

		Operation: OperationSubmit,

		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,

		OldStatus: oldStatus,
		NewStatus: order.Status,

		OldVersion: oldVersion,
		NewVersion: order.Version,

		OldRevision: oldRevision,
		NewRevision: order.Revision,

		RelatedID: "",
		Reason:    "",

		RequestID: req.RequestID,

		Timestamp: tx.Timestamp,
		TxID:      tx.TxID,
	}

	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}


	result := buildOrderOperationResult(
		order,
		req.RequestID,
		"",
		tx,
	)


	payload, err := saveIdempotencyResult(
		ctx,
		result,
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	return sdk.Success(payload)
}

// ==============================
// 发送贸易订单等待确认
// ==============================

// sendOrderForConfirmation 由订单所属出口商调用，
// 将已经正式提交的贸易订单发送给进口商确认。
//
// 本操作只改变订单生命周期状态，
// 不修改合同业务数据，不生成新的正式合同版本。
func (c *CrossBorderTradeContract) sendOrderForConfirmation() protogo.Response {


	var req SendOrderForConfirmationRequest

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
		caller,
		req.RequestID,
		"SendOrderForConfirmation",
		req.OrderID,
		req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	previousResult, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if replay {
		return sdk.Success(previousResult)
	}


	if err := validateWriteRequest(
		req.OrderWriteRequest,
	); err != nil {
		return sdk.Error(err.Error())
	}


	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderExporter(
		caller,
		order,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkRevision(
		order,
		req.ExpectedRevision,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderStatus(
		order,
		OrderStatusSubmitted,
	); err != nil {
		return sdk.Error(err.Error())
	}

	// 已进入后续贸易业务的订单不得重新送审
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}


	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
	}


	participants := CreateTradeOrderRequest{
		ImporterID: order.ImporterID,
		CarrierID:  order.CarrierID,
		BankID:     order.BankID,
	}

	if err := validateOrderParticipants(
		participants,
	); err != nil {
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


	order.Status = OrderStatusPendingConfirmation

	order.Revision = oldRevision + 1

	order.UpdatedAt = tx.Timestamp


	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}


	history := &OrderHistory{
		OrderID: order.OrderID,

		Operation: OperationSendConfirmation,

		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,

		OldStatus: oldStatus,
		NewStatus: order.Status,

		OldVersion: oldVersion,
		NewVersion: order.Version,

		OldRevision: oldRevision,
		NewRevision: order.Revision,

		RelatedID: "",
		Reason:    "",

		RequestID: req.RequestID,

		Timestamp: tx.Timestamp,
		TxID:      tx.TxID,
	}

	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}


	result := buildOrderOperationResult(
		order,
		req.RequestID,
		"",
		tx,
	)


	payload, err := saveIdempotencyResult(
		ctx,
		result,
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	return sdk.Success(payload)
}

// ==============================
// 进口商确认贸易订单
// ==============================

// confirmTradeOrder 由订单指定进口商调用，
// 对已经发送等待确认的正式贸易订单进行确认。
//
// 本操作不修改合同业务数据，不生成新的正式合同版本。
// 确认成功后，订单进入 CONFIRMED 状态。
func (c *CrossBorderTradeContract) confirmTradeOrder() protogo.Response {


	var req ConfirmTradeOrderRequest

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
		caller,
		req.RequestID,
		"ConfirmTradeOrder",
		req.OrderID,
		req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	previousResult, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if replay {
		return sdk.Success(previousResult)
	}


	if err := validateWriteRequest(
		req.OrderWriteRequest,
	); err != nil {
		return sdk.Error(err.Error())
	}

	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}


	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderImporter(
		caller,
		order,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkRevision(
		order,
		req.ExpectedRevision,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkVersion(
		order,
		req.ExpectedVersion,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderStatus(
		order,
		OrderStatusPendingConfirmation,
	); err != nil {
		return sdk.Error(err.Error())
	}

	// 已进入后续贸易业务的订单不得重新确认
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}


	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
	}


	if _, err := requireIdentityRoleByID(
		order.ExporterID,
		RoleExporter,
	); err != nil {
		return sdk.Error(err.Error())
	}

	participants := CreateTradeOrderRequest{
		ImporterID: order.ImporterID,
		CarrierID:  order.CarrierID,
		BankID:     order.BankID,
	}

	if err := validateOrderParticipants(
		participants,
	); err != nil {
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


	order.Status = OrderStatusConfirmed

	order.Revision = oldRevision + 1

	order.ConfirmedAt = tx.Timestamp
	order.UpdatedAt = tx.Timestamp


	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}


	history := &OrderHistory{
		OrderID: order.OrderID,

		Operation: OperationConfirm,

		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,

		OldStatus: oldStatus,
		NewStatus: order.Status,

		OldVersion: oldVersion,
		NewVersion: order.Version,

		OldRevision: oldRevision,
		NewRevision: order.Revision,

		RelatedID: "",
		Reason:    "",

		RequestID: req.RequestID,

		Timestamp: tx.Timestamp,
		TxID:      tx.TxID,
	}

	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}


	result := buildOrderOperationResult(
		order,
		req.RequestID,
		"",
		tx,
	)


	payload, err := saveIdempotencyResult(
		ctx,
		result,
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	return sdk.Success(payload)
}

// ==============================
// 进口商拒绝贸易订单
// ==============================

// rejectTradeOrder 由订单指定进口商调用，
// 拒绝已经发送等待确认的正式贸易订单。
//
// 拒绝成功后，订单退回 DRAFT 状态，
// 正式合同版本保持不变，修订号增加1。
// 拒绝原因写入订单操作历史。
func (c *CrossBorderTradeContract) rejectTradeOrder() protogo.Response {


	var req RejectTradeOrderRequest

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
		caller,
		req.RequestID,
		"RejectTradeOrder",
		req.OrderID,
		req,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	previousResult, replay, err := checkIdempotency(ctx)
	if err != nil {
		return sdk.Error(err.Error())
	}

	if replay {
		return sdk.Success(previousResult)
	}


	if err := validateWriteRequest(
		req.OrderWriteRequest,
	); err != nil {
		return sdk.Error(err.Error())
	}

	if req.ExpectedVersion <= InitialOrderVersion {
		return sdk.Error(ErrInvalidArgument)
	}

	// 拒绝原因必须填写
	if err := validateReason(req.Reason, true); err != nil {
		return sdk.Error(err.Error())
	}


	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderImporter(
		caller,
		order,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkRevision(
		order,
		req.ExpectedRevision,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := checkVersion(
		order,
		req.ExpectedVersion,
	); err != nil {
		return sdk.Error(err.Error())
	}


	if err := requireOrderStatus(
		order,
		OrderStatusPendingConfirmation,
	); err != nil {
		return sdk.Error(err.Error())
	}

	// 已进入后续贸易业务的订单不得拒绝
	if err := ensureOrderUnlocked(order); err != nil {
		return sdk.Error(err.Error())
	}


	if err := validateCurrentOrderVersion(order); err != nil {
		return sdk.Error(err.Error())
	}


	if _, err := requireIdentityRoleByID(
		order.ExporterID,
		RoleExporter,
	); err != nil {
		return sdk.Error(err.Error())
	}

	participants := CreateTradeOrderRequest{
		ImporterID: order.ImporterID,
		CarrierID:  order.CarrierID,
		BankID:     order.BankID,
	}

	if err := validateOrderParticipants(
		participants,
	); err != nil {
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


	order.Status = OrderStatusDraft

	order.Revision = oldRevision + 1

	order.UpdatedAt = tx.Timestamp


	if err := saveOrder(order); err != nil {
		return sdk.Error(err.Error())
	}


	history := &OrderHistory{
		OrderID: order.OrderID,

		Operation: OperationReject,

		OperatorID:  caller.IdentityID,
		OperatorOrg: caller.OrgID,

		OldStatus: oldStatus,
		NewStatus: order.Status,

		OldVersion: oldVersion,
		NewVersion: order.Version,

		OldRevision: oldRevision,
		NewRevision: order.Revision,

		RelatedID: "",
		Reason:    req.Reason,

		RequestID: req.RequestID,

		Timestamp: tx.Timestamp,
		TxID:      tx.TxID,
	}

	if err := appendOrderHistory(history); err != nil {
		return sdk.Error(err.Error())
	}


	result := buildOrderOperationResult(
		order,
		req.RequestID,
		"",
		tx,
	)


	payload, err := saveIdempotencyResult(
		ctx,
		result,
		tx,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}


	return sdk.Success(payload)
}
