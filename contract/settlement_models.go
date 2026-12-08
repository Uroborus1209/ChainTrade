package main

const (
	KeySettlementReceipt     = "settlement_receipt"
	KeySettlementFinality    = "settlement_finality"
	SettlementModeSimulated  = "SIMULATED"
	SettlementStatusSettled  = "SETTLED"
	ErrSettlementNotFound    = "ERR_SETTLEMENT_NOT_FOUND"
	ErrSettlementNotEligible = "ERR_SETTLEMENT_NOT_ELIGIBLE"
)

type ApproveLCPresentationRequest struct {
	PresentationRevisionRequest
	PresentationExpectedBasis
	SettlementID string `json:"settlement_id"`
	Reason       string `json:"reason"`
}

type SettlementReceipt struct {
	SettlementID     string `json:"settlement_id"`
	PresentationID   string `json:"presentation_id"`
	PresentationHash string `json:"presentation_hash"`
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	ContractDataHash string `json:"contract_data_hash"`
	LCID             string `json:"lc_id"`
	LCVersion        int64  `json:"lc_version"`
	LCDataHash       string `json:"lc_data_hash"`
	BLID             string `json:"bl_id"`
	BLVersion        int64  `json:"bl_version"`
	BLDataHash       string `json:"bl_data_hash"`
	PayerID          string `json:"payer_id"`
	PayeeID          string `json:"payee_id"`
	ApplicantID      string `json:"applicant_id"`
	Amount           int64  `json:"amount"`
	Currency         string `json:"currency"`
	Mode             string `json:"mode"`
	Status           string `json:"status"`
	ReviewerID       string `json:"reviewer_id"`
	ReviewReason     string `json:"review_reason"`
	ReviewedAt       int64  `json:"reviewed_at"`
	SettledAt        int64  `json:"settled_at"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
	DataHash         string `json:"data_hash"`
}

// 结算最终性记录，关联已批准的交单历史
type SettlementFinality struct {
	OrderID          string `json:"order_id"`
	LCID             string `json:"lc_id"`
	PresentationID   string `json:"presentation_id"`
	SettlementID     string `json:"settlement_id"`
	SettlementHash   string `json:"settlement_hash"`
	ApprovalRevision int64  `json:"approval_revision"`
	ApprovalDataHash string `json:"approval_data_hash"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
}
