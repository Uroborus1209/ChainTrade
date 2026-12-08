package main

const (
	DocumentTypeTradeContract       = "TRADE_CONTRACT"
	DocumentTypeBillOfLading        = "BILL_OF_LADING"
	DocumentTypeCertificateOfOrigin = "CERTIFICATE_OF_ORIGIN"
	DocumentTypeCustomsDeclaration  = "CUSTOMS_DECLARATION"
	DocumentStatusDraft             = "DRAFT"
	DocumentStatusPending           = "PENDING_REVIEW"
	DocumentStatusApproved          = "APPROVED"
	DocumentStatusRejected          = "REJECTED"
	DocumentStatusVoided            = "VOIDED"
	KeyDocument                     = "document_data"
	KeyDocumentVersion              = "document_version"
	KeyDocumentHistory              = "document_history"
	KeyOrderDocumentIndex           = "document_idx_order"
	KeyContractDocumentIndex        = "document_idx_contract"
	KeyContractDocumentUnique       = "document_unique_contract"
	ErrDocumentNotFound             = "ERR_DOCUMENT_NOT_FOUND"
	ErrDocumentExists               = "ERR_DOCUMENT_EXISTS"
	ErrContractDocumentExists       = "ERR_CONTRACT_DOCUMENT_EXISTS"
	ErrDocumentStatus               = "ERR_INVALID_DOCUMENT_STATUS"
	ErrDocumentUnchanged            = "ERR_DOCUMENT_DATA_UNCHANGED"
	ErrDocumentOriginalMismatch     = "ERR_DOCUMENT_ORIGINAL_MISMATCH"
)

type TradeDocument struct {
	DocumentID       string `json:"document_id"`
	DocumentType     string `json:"document_type"`
	OrderID          string `json:"order_id"`
	ContractVersion  int64  `json:"contract_version"`
	LatestVersion    int64  `json:"latest_version"`
	EffectiveVersion int64  `json:"effective_version"`
	PendingVersion   int64  `json:"pending_version"`
	Revision         int64  `json:"revision"`
	CreatorID        string `json:"creator_id"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}
type DocumentFile struct {
	FileHash string `json:"file_hash"`
	FileName string `json:"file_name"`
	FileURI  string `json:"file_uri"`
}
type DocumentVersion struct {
	DocumentID string `json:"document_id"`
	Version    int64  `json:"version"`
	DocumentFile
	Status       string `json:"status"`
	CreatorID    string `json:"creator_id"`
	CreatedAt    int64  `json:"created_at"`
	SubmitterID  string `json:"submitter_id"`
	SubmittedAt  int64  `json:"submitted_at"`
	ReviewerID   string `json:"reviewer_id"`
	ReviewReason string `json:"review_reason"`
	ReviewedAt   int64  `json:"reviewed_at"`
	UpdatedAt    int64  `json:"updated_at"`
}
type DocumentHistory struct {
	DocumentID      string        `json:"document_id"`
	DocumentVersion int64         `json:"document_version"`
	Revision        int64         `json:"revision"`
	Action          string        `json:"action"`
	OperatorID      string        `json:"operator_id"`
	OperatorRole    string        `json:"operator_role"`
	OldStatus       string        `json:"old_status"`
	NewStatus       string        `json:"new_status"`
	OldFile         *DocumentFile `json:"old_file,omitempty"`
	NewFile         DocumentFile  `json:"new_file"`
	Reason          string        `json:"reason,omitempty"`
	RequestID       string        `json:"request_id"`
	TxID            string        `json:"tx_id"`
	Timestamp       int64         `json:"timestamp"`
}
type DocumentWriteRequest struct {
	RequestID        string `json:"request_id"`
	OrderID          string `json:"order_id"`
	DocumentID       string `json:"document_id"`
	ExpectedRevision int64  `json:"expected_revision"`
}
type CreateDocumentRequest struct {
	RequestID       string `json:"request_id"`
	OrderID         string `json:"order_id"`
	DocumentID      string `json:"document_id"`
	DocumentType    string `json:"document_type"`
	ContractVersion int64  `json:"contract_version"`
	DocumentFile
}
type DocumentFileRequest struct {
	DocumentWriteRequest
	DocumentFile
}
type DocumentOperationResult struct {
	OrderID          string `json:"order_id"`
	DocumentID       string `json:"document_id"`
	ContractVersion  int64  `json:"contract_version"`
	Version          int64  `json:"version"`
	EffectiveVersion int64  `json:"effective_version"`
	PendingVersion   int64  `json:"pending_version"`
	Revision         int64  `json:"revision"`
	Status           string `json:"status"`
	RequestID        string `json:"request_id"`
	TxID             string `json:"tx_id"`
}

type DocumentReviewRequest struct {
	DocumentWriteRequest
	Reason string `json:"reason"`
}
