package main

const (
	PresentationStatusDraft           = "DRAFT"
	PresentationStatusPending         = "PENDING_REVIEW"
	PresentationStatusApproved        = "APPROVED"
	PresentationStatusRejected        = "REJECTED"
	PresentationStatusWithdrawn       = "WITHDRAWN"
	KeyLCPresentation                 = "lc_presentation"
	KeyLCPresentationSnapshot         = "lc_presentation_snapshot"
	KeyLCPresentationHistory          = "lc_presentation_history"
	KeyOrderPresentationIndex         = "lc_presentation_idx_order"
	KeyContractPendingPresentation    = "lc_presentation_pending"
	KeySettlementUniqueOrder          = "settlement_unique_order"
	KeySettlementUniqueLC             = "settlement_unique_lc"
	KeySettlementUniquePresentation   = "settlement_unique_presentation"
	ErrPresentationNotFound           = "ERR_PRESENTATION_NOT_FOUND"
	ErrPresentationAlreadyExists      = "ERR_PRESENTATION_ALREADY_EXISTS"
	ErrPendingPresentation            = "ERR_PENDING_PRESENTATION"
	ErrInvalidPresentationStatus      = "ERR_INVALID_PRESENTATION_STATUS"
	ErrPresentationDataUnchanged      = "ERR_PRESENTATION_DATA_UNCHANGED"
	ErrPresentationDocumentRequired   = "ERR_PRESENTATION_DOCUMENT_REQUIRED"
	ErrPresentationDocumentDuplicate  = "ERR_PRESENTATION_DOCUMENT_DUPLICATE"
	ErrPresentationBasisStale         = "ERR_PRESENTATION_BASIS_STALE"
	ErrInvalidPresentationTime        = "ERR_INVALID_PRESENTATION_TIME"
	ErrLCShipmentDeadlineExceeded     = "ERR_LC_SHIPMENT_DEADLINE_EXCEEDED"
	ErrLCPresentationDeadlineExceeded = "ERR_LC_PRESENTATION_DEADLINE_EXCEEDED"
	ErrInvalidCommercialInvoice       = "ERR_INVALID_COMMERCIAL_INVOICE"
	ErrLCContentLocked                = "ERR_LC_CONTENT_LOCKED"
	ErrSettlementAlreadyExists        = "ERR_SETTLEMENT_ALREADY_EXISTS"
)

type PresentationRequestBase struct {
	RequestID       string `json:"request_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	PresentationID  string `json:"presentation_id"`
}

type PresentationRevisionRequest struct {
	PresentationRequestBase
	ExpectedRevision int64 `json:"expected_revision"`
}

type PresentationExpectedBasis struct {
	ExpectedOrderRevision int64 `json:"expected_order_revision"`
	ExpectedLCRevision    int64 `json:"expected_lc_revision"`
	ExpectedBLRevision    int64 `json:"expected_bl_revision"`
}

type PresentationDocumentInput struct {
	DocumentType    string `json:"document_type"`
	DocumentID      string `json:"document_id"`
	DocumentVersion int64  `json:"document_version"`
}

type CommercialInvoiceInput struct {
	InvoiceNo string `json:"invoice_no"`
	IssueDate int64  `json:"issue_date"`
	DocumentFile
}

type PresentationDraftInput struct {
	LCID      string                      `json:"lc_id"`
	LCVersion int64                       `json:"lc_version"`
	BLID      string                      `json:"bl_id"`
	BLVersion int64                       `json:"bl_version"`
	Documents []PresentationDocumentInput `json:"documents"`
	Invoice   *CommercialInvoiceInput     `json:"invoice"`
	Remarks   string                      `json:"remarks"`
}

type CreateLCPresentationRequest struct {
	PresentationRequestBase
	PresentationDraftInput
}

type UpdateLCPresentationDraftRequest struct {
	PresentationRevisionRequest
	PresentationDraftInput
}

type SubmitLCPresentationRequest struct {
	PresentationRevisionRequest
	PresentationExpectedBasis
}

type PresentationReviewRequest struct {
	PresentationRevisionRequest
	Reason string `json:"reason"`
}

type PresentationDocumentRef struct {
	DocumentType    string `json:"document_type"`
	DocumentID      string `json:"document_id"`
	DocumentVersion int64  `json:"document_version"`
	ContractVersion int64  `json:"contract_version"`
	EntityID        string `json:"entity_id"`
	EntityVersion   int64  `json:"entity_version"`
	EntityDataHash  string `json:"entity_data_hash"`
	DocumentFile
}

type CommercialInvoice struct {
	InvoiceNo       string `json:"invoice_no"`
	IssueDate       int64  `json:"issue_date"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	ExporterID      string `json:"exporter_id"`
	ImporterID      string `json:"importer_id"`
	GoodsName       string `json:"goods_name"`
	Quantity        int64  `json:"quantity"`
	QuantityUnit    string `json:"quantity_unit"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency"`
	DocumentFile
	DataHash string `json:"data_hash"`
}

type LCPresentation struct {
	PresentationID  string                    `json:"presentation_id"`
	OrderID         string                    `json:"order_id"`
	ContractVersion int64                     `json:"contract_version"`
	LCID            string                    `json:"lc_id"`
	LCVersion       int64                     `json:"lc_version"`
	LCBasisHash     string                    `json:"lc_basis_hash"`
	BLID            string                    `json:"bl_id"`
	BLVersion       int64                     `json:"bl_version"`
	BLBasisHash     string                    `json:"bl_basis_hash"`
	ApplicantID     string                    `json:"applicant_id"`
	ImporterID      string                    `json:"importer_id"`
	BankID          string                    `json:"bank_id"`
	Documents       []PresentationDocumentRef `json:"documents"`
	Invoice         *CommercialInvoice        `json:"invoice"`
	SnapshotHash    string                    `json:"snapshot_hash"`
	Status          string                    `json:"status"`
	Revision        int64                     `json:"revision"`
	SettlementID    string                    `json:"settlement_id"`
	Remarks         string                    `json:"remarks"`
	CreatedAt       int64                     `json:"created_at"`
	UpdatedAt       int64                     `json:"updated_at"`
	SubmittedAt     int64                     `json:"submitted_at"`
	ReviewerID      string                    `json:"reviewer_id"`
	ReviewReason    string                    `json:"review_reason"`
	ReviewedAt      int64                     `json:"reviewed_at"`
	WithdrawReason  string                    `json:"withdraw_reason"`
	WithdrawnAt     int64                     `json:"withdrawn_at"`
}

type LCPresentationSnapshot struct {
	PresentationID   string                    `json:"presentation_id"`
	OrderID          string                    `json:"order_id"`
	ContractVersion  int64                     `json:"contract_version"`
	ContractDataHash string                    `json:"contract_data_hash"`
	LCID             string                    `json:"lc_id"`
	LCVersion        int64                     `json:"lc_version"`
	LCDataHash       string                    `json:"lc_data_hash"`
	BLID             string                    `json:"bl_id"`
	BLVersion        int64                     `json:"bl_version"`
	BLDataHash       string                    `json:"bl_data_hash"`
	ApplicantID      string                    `json:"applicant_id"`
	ImporterID       string                    `json:"importer_id"`
	BankID           string                    `json:"bank_id"`
	Amount           int64                     `json:"amount"`
	Currency         string                    `json:"currency"`
	Documents        []PresentationDocumentRef `json:"documents"`
	Invoice          *CommercialInvoice        `json:"invoice"`
	OnBoardDate      int64                     `json:"on_board_date"`
	LatestShipmentAt int64                     `json:"latest_shipment_at"`
	ExpiryAt         int64                     `json:"expiry_at"`
	PresentationDays int64                     `json:"presentation_days"`
	DeadlineAt       int64                     `json:"deadline_at"`
	Remarks          string                    `json:"remarks"`
	SubmittedAt      int64                     `json:"submitted_at"`
	SubmitRevision   int64                     `json:"submit_revision"`
	RequestID        string                    `json:"request_id"`
	TxID             string                    `json:"tx_id"`
	DataHash         string                    `json:"data_hash"`
}

type LCPresentationHistory struct {
	PresentationID  string `json:"presentation_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	Revision        int64  `json:"revision"`
	Action          string `json:"action"`
	OldStatus       string `json:"old_status"`
	NewStatus       string `json:"new_status"`
	OldDataHash     string `json:"old_data_hash"`
	NewDataHash     string `json:"new_data_hash"`
	OldLCVersion    int64  `json:"old_lc_version"`
	NewLCVersion    int64  `json:"new_lc_version"`
	OldLCBasisHash  string `json:"old_lc_basis_hash"`
	NewLCBasisHash  string `json:"new_lc_basis_hash"`
	OldBLVersion    int64  `json:"old_bl_version"`
	NewBLVersion    int64  `json:"new_bl_version"`
	OldBLBasisHash  string `json:"old_bl_basis_hash"`
	NewBLBasisHash  string `json:"new_bl_basis_hash"`
	SnapshotHash    string `json:"snapshot_hash"`
	SettlementID    string `json:"settlement_id"`
	SettlementHash  string `json:"settlement_hash"`
	OperatorID      string `json:"operator_id"`
	OperatorRole    string `json:"operator_role"`
	Reason          string `json:"reason"`
	RequestID       string `json:"request_id"`
	TxID            string `json:"tx_id"`
	Timestamp       int64  `json:"timestamp"`
}

type PresentationOperationResult struct {
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	PresentationID   string `json:"presentation_id"`
	Status           string `json:"status"`
	Revision         int64  `json:"revision"`
	DataHash         string `json:"data_hash"`
	LCID             string `json:"lc_id"`
	LCVersion        int64  `json:"lc_version"`
	BLID             string `json:"bl_id"`
	BLVersion        int64  `json:"bl_version"`
	SnapshotHash     string `json:"snapshot_hash"`
	SettlementID     string `json:"settlement_id"`
	SettlementStatus string `json:"settlement_status"`
	SettlementHash   string `json:"settlement_hash"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
}
