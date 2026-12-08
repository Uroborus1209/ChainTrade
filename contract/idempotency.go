package main

import (
	"encoding/json"
	"errors"
)

// ==================== 幂等处理上下文 ====================

// IdempotencyContext 保存当前业务请求的幂等信息
type IdempotencyContext struct {
	CallerID    string
	RequestID   string
	Method      string
	OrderID     string
	PayloadHash string
}

// ==================== 请求上下文构建 ====================

// newIdempotencyContext 根据已解析的请求构建幂等上下文
func newIdempotencyContext(
	caller *Identity,
	requestID string,
	method string,
	orderID string,
	payload interface{},
) (*IdempotencyContext, error) {

	if caller == nil {
		return nil, errors.New(ErrPermissionDenied)
	}

	if err := validateActiveIdentity(caller); err != nil {
		return nil, err
	}

	if err := validateID(caller.IdentityID); err != nil {
		return nil, err
	}

	if err := validateID(requestID); err != nil {
		return nil, err
	}

	if err := validateID(orderID); err != nil {
		return nil, err
	}

	if err := validateID(method); err != nil {
		return nil, err
	}

	if payload == nil {
		return nil, errors.New(ErrInvalidArgument)
	}

	payloadHash, err := hashJSON(payload)
	if err != nil {
		return nil, err
	}

	return &IdempotencyContext{
		CallerID:    caller.IdentityID,
		RequestID:   requestID,
		Method:      method,
		OrderID:     orderID,
		PayloadHash: payloadHash,
	}, nil
}

// ==================== 重复请求检查 ====================

// 将请求回执绑定到对应的订单历史操作
func orderHistoryOperationForMethod(method string) string {
	switch method {
	case "CreateTradeOrder":
		return OperationCreate
	case "UpdateDraftOrder":
		return OperationUpdateDraft
	case "SubmitTradeOrder":
		return OperationSubmit
	case "SendOrderForConfirmation":
		return OperationSendConfirmation
	case "ConfirmTradeOrder":
		return OperationConfirm
	case "RejectTradeOrder":
		return OperationReject
	case "ProposeOrderAmendment":
		return OperationProposeAmendment
	case "ApproveOrderAmendment":
		return OperationApproveAmendment
	case "RejectOrderAmendment":
		return OperationRejectAmendment
	case "CancelDraftOrder":
		return OperationCancelDraft
	case "ProposeOrderCancellation":
		return OperationProposeCancellation
	case "ApproveOrderCancellation":
		return OperationApproveCancellation
	case "RejectOrderCancellation":
		return OperationRejectCancellation
	default:
		return ""
	}
}

// checkIdempotency 检查请求是否已经成功执行
//
// 返回值：
// result：原始业务结果
// replay：是否为已成功处理的重复请求
// error：读取错误、请求冲突或数据损坏
func checkIdempotency(
	ctx *IdempotencyContext,
) ([]byte, bool, error) {

	if ctx == nil {
		return nil, false, errors.New(ErrInvalidArgument)
	}

	record, exists, err := loadRequestRecord(
		ctx.CallerID,
		ctx.RequestID,
	)
	if err != nil {
		return nil, false, err
	}

	if !exists {
		return nil, false, nil
	}

	if record.Method != ctx.Method ||
		record.OrderID != ctx.OrderID ||
		record.PayloadHash != ctx.PayloadHash {

		return nil, false, errors.New(
			ErrRequestIDConflict,
		)
	}

	if record.Result == "" ||
		record.TxID == "" ||
		record.CreatedAt <= 0 {

		return nil, false, errors.New(
			ErrStateCorrupted,
		)
	}

	if presentationMethod(ctx.Method) {
		var r PresentationOperationResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || !validPresentationReplayResult(ctx, record, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		o, e := loadOrder(ctx.OrderID)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrOrderNotFound)
		}
		a, e := loadLCPresentation(o, r.PresentationID)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrPresentationNotFound, ErrPermissionDenied)
		}
		if a.Revision < r.Revision || a.PresentationID != r.PresentationID || a.OrderID != ctx.OrderID || a.ContractVersion != r.ContractVersion {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		var h LCPresentationHistory
		ok, e := readJSONState(KeyLCPresentationHistory, versionField(r.PresentationID, r.Revision), &h)
		if e != nil {
			return nil, false, e
		}
		if !ok || h.PresentationID != r.PresentationID || h.OrderID != ctx.OrderID || h.ContractVersion != r.ContractVersion || h.Revision != r.Revision || h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || h.NewStatus != r.Status || h.NewDataHash != r.DataHash || h.NewLCVersion != r.LCVersion || h.NewBLVersion != r.BLVersion || h.SnapshotHash != r.SnapshotHash || h.SettlementID != r.SettlementID || h.SettlementHash != r.SettlementHash {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}
	if isTradeRegulatoryWrite(ctx.Method) {
		var r TradeRegulatoryGrantResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != record.TxID || r.UpdatedAt != record.CreatedAt || !validTradeGrantReplay(ctx.Method, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		g, ok, e := loadTradeRegulatoryGrant(ctx.OrderID, r.IdentityID, r.Scope)
		if e != nil {
			return nil, false, e
		}
		if !ok || g.Revision < r.Revision {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		h, e := readTradeGrantHistory(ctx.OrderID, r.IdentityID, r.Scope, r.Revision)
		if e != nil {
			return nil, false, e
		}
		if h.Action != ctx.Method || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.UpdatedAt != record.CreatedAt || r.GrantedBy != adminIdentityID && r.RevokedBy != adminIdentityID {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}
	if isTradeBusinessWrite(ctx.Method) {
		var r TradeOperationResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != record.TxID || !validTradeReplay(ctx.Method, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		if e := validateTradeReplayEvidence(ctx, record, &r); e != nil {
			return nil, false, e
		}
		return []byte(record.Result), true, nil
	}
	if isBLGrantWrite(ctx.Method) {
		var r BLGrantResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != record.TxID || r.UpdatedAt != record.CreatedAt || !validBLGrantReplay(ctx.Method, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		g, ok, e := loadBLGrant(ctx.OrderID, r.IdentityID)
		if e != nil {
			return nil, false, e
		}
		if !ok || g.Revision < r.Revision {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		h, e := readBLGrantHistory(ctx.OrderID, r.IdentityID, r.Revision)
		if e != nil {
			return nil, false, e
		}
		if h.Action != ctx.Method || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.UpdatedAt != record.CreatedAt || r.GrantedBy != adminIdentityID && r.RevokedBy != adminIdentityID {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}
	if isBLWriteMethod(ctx.Method) {
		var r BLOperationResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != record.TxID || !validBLReplay(ctx.Method, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		b, e := loadBL(r.BLID)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrBLNotFound)
		}
		if b.OrderID != ctx.OrderID || b.ContractVersion != r.ContractVersion || b.Revision < r.Revision {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		h, e := queryBLHistoryRecord(b, r.Revision)
		if e != nil {
			return nil, false, e
		}
		if h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || h.NewStatus != r.Status || h.NewVersion != r.Version || h.NewHolderID != r.HolderID {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}
	if isLCWriteMethod(ctx.Method) {
		var r LCOperationResult
		if json.Unmarshal([]byte(record.Result), &r) != nil || r.OrderID != ctx.OrderID || r.RequestID != ctx.RequestID || r.TxID != record.TxID || !validLCReplay(ctx.Method, &r) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		if lcAmendmentMethod(ctx.Method) {
			l, e := loadLC(r.LCID)
			if e != nil {
				return nil, false, idempotencyEvidenceError(e, ErrLCNotFound)
			}
			if l.OrderID != ctx.OrderID || l.Revision < r.LCRevision {
				return nil, false, errors.New(ErrStateCorrupted)
			}
			var h LCHistory
			ok, e := readJSONState(KeyLCHistory, versionField(r.LCID, r.LCRevision), &h)
			if e != nil {
				return nil, false, e
			}
			if !ok || h.LCID != r.LCID || h.OrderID != ctx.OrderID || h.Revision != r.LCRevision || h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || !validLCHistoryAction(&h) {
				return nil, false, errors.New(ErrStateCorrupted)
			}
			if ctx.Method == "AcceptLC" || ctx.Method == "ObjectLC" {
				if h.NewStatus != r.BeneficiaryStatus || h.NewVersion != r.LCVersion || h.AmendmentID != "" {
					return nil, false, errors.New(ErrStateCorrupted)
				}
			} else {
				if h.AmendmentID != r.AmendmentID || h.NewStatus != r.AmendmentStatus {
					return nil, false, errors.New(ErrStateCorrupted)
				}
				a, e := loadLCAmendment(r.AmendmentID)
				if e != nil {
					return nil, false, idempotencyEvidenceError(e, ErrLCAmendmentNotFound)
				}
				if a.LCID != r.LCID || a.OrderID != ctx.OrderID || !lcHistoryMatchesAmendment(&h, a) {
					return nil, false, errors.New(ErrStateCorrupted)
				}
			}
			return []byte(record.Result), true, nil
		}
		a, e := loadLCApplication(r.ApplicationID)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrLCApplicationNotFound)
		}
		if a.OrderID != ctx.OrderID || a.ContractVersion != r.ContractVersion || a.Revision < r.ApplicationRevision {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		var h LCApplicationHistory
		ok, e := readJSONState(KeyLCApplicationHistory, versionField(r.ApplicationID, r.ApplicationRevision), &h)
		if e != nil {
			return nil, false, e
		}
		if !ok || h.ApplicationID != r.ApplicationID || h.OrderID != ctx.OrderID || h.Revision != r.ApplicationRevision || h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.NewStatus != r.ApplicationStatus || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || !validLCApplicationHistoryAction(&h) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}
	if isDocumentWriteMethod(ctx.Method) {
		var result DocumentOperationResult
		if json.Unmarshal([]byte(record.Result), &result) != nil || result.OrderID != ctx.OrderID || result.RequestID != ctx.RequestID || result.TxID != record.TxID || validateID(result.DocumentID) != nil || result.ContractVersion < 1 || result.Version < 1 || result.Revision < 1 || !validDocumentReplay(ctx.Method, &result) {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		d, e := loadDocument(result.DocumentID)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrDocumentNotFound)
		}
		if d.OrderID != ctx.OrderID || d.ContractVersion != result.ContractVersion || d.Revision < result.Revision {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		v, e := loadDocumentVersion(result.DocumentID, result.Version)
		if e != nil {
			return nil, false, idempotencyEvidenceError(e, ErrVersionNotFound)
		}
		var h DocumentHistory
		ok, e := readJSONState(KeyDocumentHistory, versionField(result.DocumentID, result.Revision), &h)
		if e != nil {
			return nil, false, e
		}
		if !ok || h.DocumentID != result.DocumentID || h.DocumentVersion != result.Version || h.Revision != result.Revision || h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || h.NewStatus != result.Status || h.NewFile != v.DocumentFile {
			return nil, false, errors.New(ErrStateCorrupted)
		}
		return []byte(record.Result), true, nil
	}

	var result OrderOperationResult

	if err := json.Unmarshal(
		[]byte(record.Result),
		&result,
	); err != nil {
		return nil, false, errors.New(
			ErrStateCorrupted,
		)
	}

	if result.OrderID != ctx.OrderID ||
		result.RequestID != ctx.RequestID ||
		result.TxID != record.TxID || result.Revision < 1 || result.Version < 0 {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	order, err := loadOrder(ctx.OrderID)
	if err != nil {
		return nil, false, err
	}
	sequence, err := loadHistorySequence(ctx.OrderID)
	if err != nil {
		return nil, false, err
	}
	if sequence != order.Revision || result.Revision > sequence || result.Version > order.Version {
		return nil, false, errors.New(ErrStateCorrupted)
	}
	var history OrderHistory
	ok, err := readJSONState(KeyOrderHistory, historyField(ctx.OrderID, result.Revision), &history)
	if err != nil {
		return nil, false, err
	}
	wantOperation := orderHistoryOperationForMethod(ctx.Method)
	if !ok || wantOperation == "" || validateOrderHistoryRecord(ctx.OrderID, &history, result.Revision) != nil ||
		history.Operation != wantOperation || history.OperatorID != ctx.CallerID ||
		history.RequestID != ctx.RequestID || history.TxID != record.TxID ||
		history.OldRevision+1 != history.NewRevision || history.NewRevision != result.Revision ||
		history.NewVersion != result.Version || history.NewStatus != result.Status ||
		history.RelatedID != result.RelatedID || history.Timestamp != record.CreatedAt {
		return nil, false, errors.New(ErrStateCorrupted)
	}

	return []byte(record.Result), true, nil
}

// 校验交单请求重放的结果记录
func validPresentationReplayResult(ctx *IdempotencyContext, record *OrderRequestRecord, r *PresentationOperationResult) bool {
	return ctx != nil && record != nil && r != nil && presentationMethod(ctx.Method) &&
		record.Method == ctx.Method && record.OrderID == ctx.OrderID &&
		record.RequestID == ctx.RequestID && record.TxID != "" &&
		r.OrderID == ctx.OrderID && r.RequestID == ctx.RequestID &&
		r.TxID == record.TxID && validateID(r.PresentationID) == nil &&
		r.Revision >= 1 && pdfHashPattern.MatchString(r.DataHash)
}

// 统一处理幂等记录缺失及读取错误
func idempotencyEvidenceError(err error, missing ...string) error {
	if err == nil {
		return nil
	}
	for _, code := range missing {
		if err.Error() == code {
			return errors.New(ErrStateCorrupted)
		}
	}
	return err
}

// 校验交易请求重放对应的业务历史
func validateTradeReplayEvidence(ctx *IdempotencyContext, record *OrderRequestRecord, r *TradeOperationResult) error {
	bad := errors.New(ErrStateCorrupted)
	if ctx == nil || record == nil || r == nil || record.CallerID != ctx.CallerID || record.Method != ctx.Method || record.OrderID != ctx.OrderID {
		return bad
	}
	o, e := loadOrder(ctx.OrderID)
	if e != nil {
		return idempotencyEvidenceError(e, ErrOrderNotFound)
	}
	switch {
	case ctx.Method == "DeliverGoods":
		receipt, stored, e := readDeliveryReceipt(ctx.OrderID)
		if e != nil {
			return idempotencyEvidenceError(e, ErrDeliveryNotFound)
		}
		if receipt == nil || stored == nil || receipt.CarrierID != ctx.CallerID || receipt.RequestID != ctx.RequestID || receipt.TxID != record.TxID || receipt.CreatedAt != record.CreatedAt || *stored != *r {
			return bad
		}
		return nil

	case shipmentKind(ctx.Method) != "":
		b, e := loadBL(r.BLID)
		if e != nil {
			return idempotencyEvidenceError(e, ErrBLNotFound)
		}
		s, e := loadOrderShipmentContext(o, b)
		if e != nil {
			return e
		}
		h, e := loadShipmentEvent(s, b, r.Revision)
		if e != nil {
			return e
		}
		if e = checkShipmentEventPredecessor(s, b, h); e != nil {
			return e
		}
		if h.OperatorID != ctx.CallerID || h.EventType != shipmentKind(ctx.Method) || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.Timestamp != record.CreatedAt || h.EventID != r.EventID || h.DataHash != r.EventDataHash || h.NewStatus != r.Status {
			return bad
		}
		return nil

	case inspectionMethod(ctx.Method):
		a, e := loadInspection(o, r.ApplicationID)
		if e != nil {
			return idempotencyEvidenceError(e, ErrInspectionNotFound, ErrPermissionDenied)
		}
		if a.Revision < r.ApplicationRevision {
			return bad
		}
		h, e := checkTradeHistory(KeyInspectionHistory, "INSPECTION", r.ApplicationID, ctx.OrderID, r.ContractVersion, r.ApplicationRevision, r.ApplicationStatus, r.ApplicationDataHash, record.CreatedAt)
		if e != nil {
			return e
		}
		if h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID {
			return bad
		}
		return nil

	case originMethod(ctx.Method):
		a, e := loadOriginApplication(o, r.ApplicationID)
		if e != nil {
			return idempotencyEvidenceError(e, ErrOriginApplicationNotFound, ErrPermissionDenied)
		}
		if a.Revision < r.ApplicationRevision {
			return bad
		}
		h, e := checkTradeHistory(KeyOriginAppHistory, "ORIGIN_APPLICATION", r.ApplicationID, ctx.OrderID, r.ContractVersion, r.ApplicationRevision, r.ApplicationStatus, r.ApplicationDataHash, record.CreatedAt)
		if e != nil {
			return e
		}
		if h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID {
			return bad
		}
		return nil

	case customsMethod(ctx.Method):
		a, e := loadCustomsApplicationMode(o, r.ApplicationID, true)
		if e != nil {
			return idempotencyEvidenceError(e, ErrCustomsApplicationNotFound, ErrPermissionDenied)
		}
		if a.Revision < r.ApplicationRevision {
			return bad
		}
		h, e := checkTradeHistory(KeyCustomsAppHistory, "CUSTOMS_APPLICATION", r.ApplicationID, ctx.OrderID, r.ContractVersion, r.ApplicationRevision, r.ApplicationStatus, r.ApplicationDataHash, record.CreatedAt)
		if e != nil {
			return e
		}
		if h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID {
			return bad
		}
		return nil

	case ctx.Method == "ReleaseCustoms":
		_, e := readCustomsRelease(o)
		if e != nil {
			return idempotencyEvidenceError(e, ErrCustomsReleaseRequired)
		}
		h, e := checkTradeHistory(KeyCustomsHistory, "CUSTOMS", r.EntityID, ctx.OrderID, r.ContractVersion, r.Revision, r.Status, r.EntityDataHash, record.CreatedAt)
		if e != nil {
			return e
		}
		if h.Action != ctx.Method || h.OperatorID != ctx.CallerID || h.RequestID != ctx.RequestID || h.TxID != record.TxID || h.RelatedID != r.ReleaseID {
			return bad
		}
		return nil
	}
	return bad
}

// ==================== 成功请求记录 ====================

// saveIdempotencyResult 保存成功执行的业务请求
//
// 必须在所有业务状态写入成功后调用。
// 保存失败时，整个业务方法必须返回 sdk.Error。
func saveIdempotencyResult(
	ctx *IdempotencyContext,
	result *OrderOperationResult,
	tx *TransactionInfo,
) ([]byte, error) {

	if ctx == nil || result == nil || tx == nil {
		return nil, errors.New(ErrInvalidArgument)
	}

	if tx.TxID == "" || tx.Timestamp <= 0 {
		return nil, errors.New(ErrInternal)
	}

	if result.OrderID != ctx.OrderID ||
		result.RequestID != ctx.RequestID ||
		result.TxID != tx.TxID {

		return nil, errors.New(ErrInternal)
	}

	data, err := json.Marshal(result)
	if err != nil {
		return nil, errors.New(ErrJSONEncode)
	}

	record := &OrderRequestRecord{
		RequestID:   ctx.RequestID,
		CallerID:    ctx.CallerID,
		Method:      ctx.Method,
		OrderID:     ctx.OrderID,
		PayloadHash: ctx.PayloadHash,

		Result: string(data),

		TxID:      tx.TxID,
		CreatedAt: tx.Timestamp,
	}

	if err := createRequestRecord(record); err != nil {
		return nil, err
	}

	return data, nil
}

// ==================== 统一业务结果构建 ====================

// buildOrderOperationResult 构建订单写入操作的统一返回结果
func buildOrderOperationResult(
	order *TradeOrder,
	requestID string,
	relatedID string,
	tx *TransactionInfo,
) *OrderOperationResult {

	return &OrderOperationResult{
		OrderID: order.OrderID,

		Status:   order.Status,
		Version:  order.Version,
		Revision: order.Revision,

		RelatedID: relatedID,

		RequestID: requestID,
		TxID:      tx.TxID,
	}
}

func isDocumentWriteMethod(method string) bool {
	switch method {
	case "CreateDocument", "UpdateDocumentDraft", "SubmitDocument", "CreateDocumentVersion", "ApproveDocument", "RejectDocument":
		return true
	}
	return false
}

func validDocumentReplay(method string, r *DocumentOperationResult) bool {
	if r.Version > r.Revision || r.EffectiveVersion < 0 || r.EffectiveVersion > r.Version {
		return false
	}
	switch method {
	case "CreateDocument":
		return r.Version == 1 && r.Revision == 1 && r.Status == DocumentStatusDraft && r.PendingVersion == 1 && r.EffectiveVersion == 0
	case "UpdateDocumentDraft", "CreateDocumentVersion":
		return r.Status == DocumentStatusDraft && r.PendingVersion == r.Version && r.EffectiveVersion < r.Version
	case "SubmitDocument":
		return r.Status == DocumentStatusPending && r.PendingVersion == r.Version && r.EffectiveVersion < r.Version
	case "ApproveDocument":
		return r.Status == DocumentStatusApproved && r.PendingVersion == 0 && r.EffectiveVersion == r.Version
	case "RejectDocument":
		return r.Status == DocumentStatusRejected && r.PendingVersion == 0 && r.EffectiveVersion < r.Version
	}
	return false
}
