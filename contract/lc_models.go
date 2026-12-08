package main

const (
	LCApplicationStatusDraft        = "DRAFT"
	LCApplicationStatusPending      = "PENDING_REVIEW"
	LCApplicationStatusApproved     = "APPROVED"
	LCApplicationStatusRejected     = "REJECTED"
	LCApplicationStatusWithdrawn    = "WITHDRAWN"
	LCStatusIssued                  = "ISSUED"
	LCBeneficiaryStatusPending      = "PENDING"
	DocumentTypeCommercialInvoice   = "COMMERCIAL_INVOICE"
	KeyLCApplication                = "lc_application"
	KeyLCApplicationHistory         = "lc_application_history"
	KeyLC                           = "lc_data"
	KeyLCVersion                    = "lc_version"
	KeyLCHistory                    = "lc_history"
	KeyOrderLCApplicationIndex      = "lc_idx_order_application"
	KeyOrderLCUnique                = "lc_unique_order"
	KeyContractPendingLCApplication = "lc_pending_application"
	ErrLCAlreadyExists              = "ERR_LC_ALREADY_EXISTS"
	ErrLCApplicationNotFound        = "ERR_LC_APPLICATION_NOT_FOUND"
	ErrLCApplicationAlreadyExists   = "ERR_LC_APPLICATION_ALREADY_EXISTS"
	ErrPendingLCApplication         = "ERR_PENDING_LC_APPLICATION"
	ErrInvalidLCApplicationStatus   = "ERR_INVALID_LC_APPLICATION_STATUS"
	ErrInvalidLCExpiry              = "ERR_INVALID_LC_EXPIRY"
	ErrInvalidLCShipmentDeadline    = "ERR_INVALID_LC_SHIPMENT_DEADLINE"
	ErrInvalidLCPresentationPeriod  = "ERR_INVALID_LC_PRESENTATION_PERIOD"
	ErrInvalidLCRequiredDocuments   = "ERR_INVALID_LC_REQUIRED_DOCUMENTS"
	ErrLCContractDocumentRequired   = "ERR_LC_CONTRACT_DOCUMENT_REQUIRED"
	ErrLCDataUnchanged              = "ERR_LC_DATA_UNCHANGED"
)

type LCTermsInput struct {
	ExpiryAt          int64    `json:"expiry_at"`
	LatestShipmentAt  int64    `json:"latest_shipment_at"`
	PresentationDays  int64    `json:"presentation_days"`
	RequiredDocuments []string `json:"required_documents"`
	AdditionalTerms   string   `json:"additional_terms"`
}
type LCBusinessData struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	LCTermsInput
}
type LCApplication struct {
	ApplicationID   string `json:"application_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	ApplicantID     string `json:"applicant_id"`
	BeneficiaryID   string `json:"beneficiary_id"`
	BankID          string `json:"bank_id"`
	LCBusinessData
	Status         string `json:"status"`
	Revision       int64  `json:"revision"`
	IssuedLCID     string `json:"issued_lc_id"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
	SubmittedAt    int64  `json:"submitted_at"`
	ReviewerID     string `json:"reviewer_id"`
	ReviewReason   string `json:"review_reason"`
	ReviewedAt     int64  `json:"reviewed_at"`
	WithdrawReason string `json:"withdraw_reason"`
	WithdrawnAt    int64  `json:"withdrawn_at"`
}
type LetterOfCredit struct {
	LCID               string `json:"lc_id"`
	ApplicationID      string `json:"application_id"`
	OrderID            string `json:"order_id"`
	ContractVersion    int64  `json:"contract_version"`
	ApplicantID        string `json:"applicant_id"`
	BeneficiaryID      string `json:"beneficiary_id"`
	BankID             string `json:"bank_id"`
	Status             string `json:"status"`
	Version            int64  `json:"version"`
	Revision           int64  `json:"revision"`
	BeneficiaryStatus  string `json:"beneficiary_status"`
	BeneficiaryReason  string `json:"beneficiary_reason"`
	BeneficiaryAt      int64  `json:"beneficiary_at"`
	PendingAmendmentID string `json:"pending_amendment_id"`
	IssuedAt           int64  `json:"issued_at"`
	UpdatedAt          int64  `json:"updated_at"`
	ClosedAt           int64  `json:"closed_at"`
}
type LCVersion struct {
	LCID            string `json:"lc_id"`
	Version         int64  `json:"version"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	ApplicantID     string `json:"applicant_id"`
	BeneficiaryID   string `json:"beneficiary_id"`
	BankID          string `json:"bank_id"`
	LCBusinessData
	DocumentFile
	ContractDocumentID      string `json:"contract_document_id"`
	ContractDocumentVersion int64  `json:"contract_document_version"`
	ContractDocumentHash    string `json:"contract_document_hash"`
	AmendmentID             string `json:"amendment_id"`
	DataHash                string `json:"data_hash"`
	OperatorID              string `json:"operator_id"`
	Operation               string `json:"operation"`
	CreatedAt               int64  `json:"created_at"`
	TxID                    string `json:"tx_id"`
}
type LCApplicationHistory struct {
	ApplicationID string          `json:"application_id"`
	OrderID       string          `json:"order_id"`
	Revision      int64           `json:"revision"`
	Action        string          `json:"action"`
	OperatorID    string          `json:"operator_id"`
	OperatorRole  string          `json:"operator_role"`
	OldStatus     string          `json:"old_status"`
	NewStatus     string          `json:"new_status"`
	OldData       *LCBusinessData `json:"old_data"`
	NewData       LCBusinessData  `json:"new_data"`
	Reason        string          `json:"reason"`
	RequestID     string          `json:"request_id"`
	TxID          string          `json:"tx_id"`
	Timestamp     int64           `json:"timestamp"`
}
type LCHistory struct {
	LCID          string `json:"lc_id"`
	OrderID       string `json:"order_id"`
	ApplicationID string `json:"application_id"`
	AmendmentID   string `json:"amendment_id"`
	Revision      int64  `json:"revision"`
	OldVersion    int64  `json:"old_version"`
	NewVersion    int64  `json:"new_version"`
	Action        string `json:"action"`
	OperatorID    string `json:"operator_id"`
	OperatorRole  string `json:"operator_role"`
	OldStatus     string `json:"old_status"`
	NewStatus     string `json:"new_status"`
	OldDataHash   string `json:"old_data_hash"`
	NewDataHash   string `json:"new_data_hash"`
	Reason        string `json:"reason"`
	RequestID     string `json:"request_id"`
	TxID          string `json:"tx_id"`
	Timestamp     int64  `json:"timestamp"`
}
type LCRequestBase struct {
	RequestID     string `json:"request_id"`
	OrderID       string `json:"order_id"`
	ApplicationID string `json:"application_id"`
}
type CreateLCApplicationRequest struct {
	LCRequestBase
	ContractVersion int64 `json:"contract_version"`
	LCTermsInput
}
type LCApplicationWriteRequest struct {
	LCRequestBase
	ExpectedRevision int64 `json:"expected_revision"`
}
type UpdateLCApplicationRequest struct {
	LCApplicationWriteRequest
	LCTermsInput
}
type ReviewLCApplicationRequest struct {
	LCApplicationWriteRequest
	Reason string `json:"reason"`
}
type ApproveLCApplicationRequest struct {
	LCRequestBase
	LCID                        string `json:"lc_id"`
	ExpectedApplicationRevision int64  `json:"expected_application_revision"`
	ExpectedOrderRevision       int64  `json:"expected_order_revision"`
	DocumentFile
	Reason string `json:"reason"`
}
type LCOperationResult struct {
	OrderID             string `json:"order_id"`
	ContractVersion     int64  `json:"contract_version"`
	ApplicationID       string `json:"application_id"`
	ApplicationStatus   string `json:"application_status"`
	ApplicationRevision int64  `json:"application_revision"`
	LCID                string `json:"lc_id"`
	LCStatus            string `json:"lc_status"`
	LCVersion           int64  `json:"lc_version"`
	LCRevision          int64  `json:"lc_revision"`
	BeneficiaryStatus   string `json:"beneficiary_status"`
	AmendmentID         string `json:"amendment_id"`
	AmendmentStatus     string `json:"amendment_status"`
	AmendmentRevision   int64  `json:"amendment_revision"`
	RequestID           string `json:"request_id"`
	TxID                string `json:"tx_id"`
}
