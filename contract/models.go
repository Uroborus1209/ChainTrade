package main

// ==================== 身份授权 ====================

// Identity 链上身份授权记录
type Identity struct {
	IdentityID string `json:"identity_id"`
	Address    string `json:"address"`
	OrgID      string `json:"org_id"`
	Role       string `json:"role"`
	Name       string `json:"name"`

	Enabled bool `json:"enabled"`

	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}

// ==================== 合同核心数据 ====================

// OrderBusinessData 可通过合法业务流程修改的合同内容
type OrderBusinessData struct {
	GoodsName string `json:"goods_name"`
	GoodsDesc string `json:"goods_desc"`

	Quantity     int64  `json:"quantity"`
	QuantityUnit string `json:"quantity_unit"`

	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`

	DeparturePort   string `json:"departure_port"`
	DestinationPort string `json:"destination_port"`

	TradeTerm string `json:"trade_term"`

	PDFHash string `json:"pdf_hash"`
	PDFName string `json:"pdf_name"`
	PDFURI  string `json:"pdf_uri"`
}

// ==================== 当前订单 ====================

// TradeOrder 订单主数据
type TradeOrder struct {
	OrderID    string `json:"order_id"`
	ContractNo string `json:"contract_no"`

	ExporterID string `json:"exporter_id"`
	ImporterID string `json:"importer_id"`
	CarrierID  string `json:"carrier_id"`
	BankID     string `json:"bank_id"`

	OrderBusinessData

	Status   string `json:"status"`
	Version  int64  `json:"version"`
	Revision int64  `json:"revision"`

	LCOpened bool `json:"lc_opened"`
	BLIssued bool `json:"bl_issued"`

	CreatedAt   int64 `json:"created_at"`
	UpdatedAt   int64 `json:"updated_at"`
	SubmittedAt int64 `json:"submitted_at"`
	ConfirmedAt int64 `json:"confirmed_at"`
	CompletedAt int64 `json:"completed_at"`
	CancelledAt int64 `json:"cancelled_at"`
}

// ==================== 正式历史版本 ====================

// OrderVersionSnapshot 正式合同完整业务快照
type OrderVersionSnapshot struct {
	OrderID    string `json:"order_id"`
	ContractNo string `json:"contract_no"`

	ExporterID string `json:"exporter_id"`
	ImporterID string `json:"importer_id"`
	CarrierID  string `json:"carrier_id"`
	BankID     string `json:"bank_id"`

	OrderBusinessData
}

// OrderVersion 不可覆盖的正式合同版本
type OrderVersion struct {
	OrderID string `json:"order_id"`
	Version int64  `json:"version"`

	OrderData OrderVersionSnapshot `json:"order_data"`

	OrderDataHash string `json:"order_data_hash"`

	Operation  string `json:"operation"`
	OperatorID string `json:"operator_id"`

	CreatedAt int64  `json:"created_at"`
	TxID      string `json:"tx_id"`
}

// ==================== 订单变更申请 ====================

// OrderAmendment 订单变更申请
type OrderAmendment struct {
	AmendmentID string `json:"amendment_id"`
	OrderID     string `json:"order_id"`

	OldVersion int64 `json:"old_version"`
	NewVersion int64 `json:"new_version"`

	NewOrderData OrderBusinessData `json:"new_order_data"`

	ApplicantID string `json:"applicant_id"`
	Reason      string `json:"reason"`

	Status string `json:"status"`

	ReviewerID   string `json:"reviewer_id"`
	ReviewReason string `json:"review_reason"`

	CreatedAt  int64 `json:"created_at"`
	ReviewedAt int64 `json:"reviewed_at"`

	CreatedTxID  string `json:"created_tx_id"`
	ReviewedTxID string `json:"reviewed_tx_id"`
}

// ==================== 订单取消申请 ====================

// OrderCancellation 订单取消申请
type OrderCancellation struct {
	CancellationID string `json:"cancellation_id"`
	OrderID        string `json:"order_id"`

	OrderVersion int64 `json:"order_version"`

	ApplicantID string `json:"applicant_id"`
	Reason      string `json:"reason"`

	Status string `json:"status"`

	ReviewerID   string `json:"reviewer_id"`
	ReviewReason string `json:"review_reason"`

	CreatedAt  int64 `json:"created_at"`
	ReviewedAt int64 `json:"reviewed_at"`

	CreatedTxID  string `json:"created_tx_id"`
	ReviewedTxID string `json:"reviewed_tx_id"`
}

// ==================== 操作历史 ====================

// OrderHistory 订单业务操作历史
type OrderHistory struct {
	OrderID  string `json:"order_id"`
	Sequence int64  `json:"sequence"`

	Operation string `json:"operation"`

	OperatorID  string `json:"operator_id"`
	OperatorOrg string `json:"operator_org"`

	OldStatus string `json:"old_status"`
	NewStatus string `json:"new_status"`

	OldVersion int64 `json:"old_version"`
	NewVersion int64 `json:"new_version"`

	OldRevision int64 `json:"old_revision"`
	NewRevision int64 `json:"new_revision"`

	RelatedID string `json:"related_id"`
	Reason    string `json:"reason"`

	RequestID string `json:"request_id"`

	Timestamp int64  `json:"timestamp"`
	TxID      string `json:"tx_id"`
}

// ==================== 幂等记录 ====================

// OrderRequestRecord 已成功处理的业务请求
type OrderRequestRecord struct {
	RequestID string `json:"request_id"`
	CallerID  string `json:"caller_id"`

	Method  string `json:"method"`
	OrderID string `json:"order_id"`

	PayloadHash string `json:"payload_hash"`

	Result string `json:"result"`

	TxID      string `json:"tx_id"`
	CreatedAt int64  `json:"created_at"`
}

// ==================== 公共请求参数 ====================

// OrderWriteRequest 已有订单写入操作的公共参数
type OrderWriteRequest struct {
	RequestID string `json:"request_id"`
	OrderID   string `json:"order_id"`

	ExpectedRevision int64 `json:"expected_revision"`
}

// ==================== 创建订单 ====================

type CreateTradeOrderRequest struct {
	RequestID  string `json:"request_id"`
	OrderID    string `json:"order_id"`
	ContractNo string `json:"contract_no"`

	ImporterID string `json:"importer_id"`
	CarrierID  string `json:"carrier_id"`
	BankID     string `json:"bank_id"`

	OrderBusinessData
}

// ==================== 修改草稿 ====================

type UpdateDraftOrderRequest struct {
	OrderWriteRequest
	OrderBusinessData
}

// ==================== 提交及确认 ====================

type SubmitTradeOrderRequest struct {
	OrderWriteRequest
}

type SendOrderForConfirmationRequest struct {
	OrderWriteRequest
}

type ConfirmTradeOrderRequest struct {
	OrderWriteRequest

	ExpectedVersion int64 `json:"expected_version"`
}

type RejectTradeOrderRequest struct {
	OrderWriteRequest

	ExpectedVersion int64  `json:"expected_version"`
	Reason          string `json:"reason"`
}

// ==================== 变更申请 ====================

type ProposeOrderAmendmentRequest struct {
	OrderWriteRequest

	AmendmentID     string `json:"amendment_id"`
	ExpectedVersion int64  `json:"expected_version"`

	Reason string `json:"reason"`

	NewOrderData OrderBusinessData `json:"new_order_data"`
}

type ReviewOrderAmendmentRequest struct {
	OrderWriteRequest

	AmendmentID     string `json:"amendment_id"`
	ExpectedVersion int64  `json:"expected_version"`

	ReviewReason string `json:"review_reason"`
}

// ==================== 取消申请 ====================

type CancelDraftOrderRequest struct {
	OrderWriteRequest

	Reason string `json:"reason"`
}

type ProposeOrderCancellationRequest struct {
	OrderWriteRequest

	CancellationID  string `json:"cancellation_id"`
	ExpectedVersion int64  `json:"expected_version"`

	Reason string `json:"reason"`
}

type ReviewOrderCancellationRequest struct {
	OrderWriteRequest

	CancellationID  string `json:"cancellation_id"`
	ExpectedVersion int64  `json:"expected_version"`

	ReviewReason string `json:"review_reason"`
}

// ==================== 业务操作结果 ====================

// OrderOperationResult 写入操作的统一返回结构
type OrderOperationResult struct {
	OrderID string `json:"order_id"`

	Status   string `json:"status"`
	Version  int64  `json:"version"`
	Revision int64  `json:"revision"`

	RelatedID string `json:"related_id"`

	RequestID string `json:"request_id"`
	TxID      string `json:"tx_id"`
}
