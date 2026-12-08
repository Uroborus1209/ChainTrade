package main

const (
	BLStatusSurrendered            = "SURRENDERED"
	BLStatusDelivered              = "DELIVERED"
	BLConfirmationAccepted         = "ACCEPTED"
	BLConfirmationObjected         = "OBJECTED"
	BLAmendmentPending             = "PENDING_HOLDER_REVIEW"
	BLAmendmentApproved            = "APPROVED"
	BLAmendmentRejected            = "REJECTED"
	BLTransferPending              = "PENDING"
	BLTransferAccepted             = "ACCEPTED"
	BLTransferRejected             = "REJECTED"
	BLTransferWithdrawn            = "WITHDRAWN"
	BLSurrenderPending             = "PENDING"
	BLSurrenderApproved            = "APPROVED"
	BLSurrenderRejected            = "REJECTED"
	BLSurrenderWithdrawn           = "WITHDRAWN"
	BLTransferExporterToBank       = "EXPORTER_TO_BANK"
	BLTransferBankToImporter       = "BANK_TO_IMPORTER"
	KeyBLAmendment                 = "bl_amendment"
	KeyBLTransfer                  = "bl_transfer"
	KeyBLSurrender                 = "bl_surrender"
	KeyBLAmendmentIndex            = "bl_idx_amendment"
	KeyBLTransferIndex             = "bl_idx_transfer"
	KeyBLSurrenderIndex            = "bl_idx_surrender"
	ErrInvalidBLConfirmationStatus = "ERR_INVALID_BL_CONFIRMATION_STATUS"
	ErrBLNotAccepted               = "ERR_BL_NOT_ACCEPTED"
	ErrBLFileUnchanged             = "ERR_BL_FILE_UNCHANGED"
	ErrBLContentLocked             = "ERR_BL_CONTENT_LOCKED"
	ErrBLAmendmentNotFound         = "ERR_BL_AMENDMENT_NOT_FOUND"
	ErrBLAmendmentAlreadyExists    = "ERR_BL_AMENDMENT_ALREADY_EXISTS"
	ErrInvalidBLAmendmentStatus    = "ERR_INVALID_BL_AMENDMENT_STATUS"
	ErrPendingBLAmendment          = "ERR_PENDING_BL_AMENDMENT"
	ErrBLTransferNotFound          = "ERR_BL_TRANSFER_NOT_FOUND"
	ErrBLTransferAlreadyExists     = "ERR_BL_TRANSFER_ALREADY_EXISTS"
	ErrInvalidBLTransferStatus     = "ERR_INVALID_BL_TRANSFER_STATUS"
	ErrPendingBLTransfer           = "ERR_PENDING_BL_TRANSFER"
	ErrBLNotHolder                 = "ERR_BL_NOT_HOLDER"
	ErrInvalidBLTransferPath       = "ERR_INVALID_BL_TRANSFER_PATH"
	ErrBLSettlementRequired        = "ERR_BL_SETTLEMENT_REQUIRED"
	ErrBLSurrenderNotFound         = "ERR_BL_SURRENDER_NOT_FOUND"
	ErrBLSurrenderAlreadyExists    = "ERR_BL_SURRENDER_ALREADY_EXISTS"
	ErrInvalidBLSurrenderStatus    = "ERR_INVALID_BL_SURRENDER_STATUS"
	ErrPendingBLSurrender          = "ERR_PENDING_BL_SURRENDER"
)

type BLAmendment struct {
	AmendmentID  string         `json:"amendment_id"`
	BLID         string         `json:"bl_id"`
	OrderID      string         `json:"order_id"`
	BaseVersion  int64          `json:"base_version"`
	NewVersion   int64          `json:"new_version"`
	Revision     int64          `json:"revision"`
	ProposedData BLBusinessData `json:"proposed_data"`
	ProposedFile DocumentFile   `json:"proposed_file"`
	Status       string         `json:"status"`
	ApplicantID  string         `json:"applicant_id"`
	ApplyReason  string         `json:"apply_reason"`
	AppliedAt    int64          `json:"applied_at"`
	ReviewerID   string         `json:"reviewer_id"`
	ReviewReason string         `json:"review_reason"`
	ReviewedAt   int64          `json:"reviewed_at"`
	UpdatedAt    int64          `json:"updated_at"`
}

type BLTransfer struct {
	TransferID     string `json:"transfer_id"`
	BLID           string `json:"bl_id"`
	OrderID        string `json:"order_id"`
	BLVersion      int64  `json:"bl_version"`
	BLVersionHash  string `json:"bl_version_hash"`
	TransferNo     int64  `json:"transfer_no"`
	FromHolderID   string `json:"from_holder_id"`
	ToHolderID     string `json:"to_holder_id"`
	TransferType   string `json:"transfer_type"`
	Status         string `json:"status"`
	Revision       int64  `json:"revision"`
	ApplyReason    string `json:"apply_reason"`
	AppliedAt      int64  `json:"applied_at"`
	ReviewerID     string `json:"reviewer_id"`
	ReviewReason   string `json:"review_reason"`
	ReviewedAt     int64  `json:"reviewed_at"`
	WithdrawReason string `json:"withdraw_reason"`
	WithdrawnAt    int64  `json:"withdrawn_at"`
	UpdatedAt      int64  `json:"updated_at"`
	SettlementID   string `json:"settlement_id,omitempty"`
	SettlementHash string `json:"settlement_hash,omitempty"`
}

type BLSurrender struct {
	SurrenderID    string `json:"surrender_id"`
	BLID           string `json:"bl_id"`
	OrderID        string `json:"order_id"`
	BLVersion      int64  `json:"bl_version"`
	BLVersionHash  string `json:"bl_version_hash"`
	HolderID       string `json:"holder_id"`
	CarrierID      string `json:"carrier_id"`
	Status         string `json:"status"`
	Revision       int64  `json:"revision"`
	ApplyReason    string `json:"apply_reason"`
	AppliedAt      int64  `json:"applied_at"`
	ReviewerID     string `json:"reviewer_id"`
	ReviewReason   string `json:"review_reason"`
	ReviewedAt     int64  `json:"reviewed_at"`
	WithdrawReason string `json:"withdraw_reason"`
	WithdrawnAt    int64  `json:"withdrawn_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type BLConfirmationRequest struct {
	BLWriteRequest
	Reason string `json:"reason"`
}
type ProposeBLAmendmentRequest struct {
	BLWriteRequest
	AmendmentID string `json:"amendment_id"`
	BLTransportInput
	DocumentFile
	Reason string `json:"reason"`
}
type BLAmendmentReviewRequest struct {
	BLWriteRequest
	AmendmentID                 string `json:"amendment_id"`
	ExpectedApplicationRevision int64  `json:"expected_application_revision"`
	Reason                      string `json:"reason"`
}
type ProposeBLTransferRequest struct {
	BLWriteRequest
	TransferID string `json:"transfer_id"`
	ToHolderID string `json:"to_holder_id"`
	Reason     string `json:"reason"`
}
type BLTransferReviewRequest struct {
	BLWriteRequest
	TransferID                  string `json:"transfer_id"`
	ExpectedApplicationRevision int64  `json:"expected_application_revision"`
	Reason                      string `json:"reason"`
}
type RequestBLSurrenderRequest struct {
	BLWriteRequest
	SurrenderID string `json:"surrender_id"`
	Reason      string `json:"reason"`
}
type BLSurrenderReviewRequest struct {
	BLWriteRequest
	SurrenderID                 string `json:"surrender_id"`
	ExpectedApplicationRevision int64  `json:"expected_application_revision"`
	Reason                      string `json:"reason"`
}
