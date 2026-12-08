package main

const (
	KeyCustoms                    = "customs_data"
	KeyCustomsVersion             = "customs_version"
	KeyCustomsApplication         = "customs_application"
	KeyCustomsUniqueContract      = "customs_unique_contract"
	KeyCustomsPending             = "customs_pending"
	KeyCustomsIndex               = "customs_idx_contract"
	KeyCustomsDocumentUnique      = "customs_document_unique"
	KeyCustomsAppHistory          = "customs_app_history"
	KeyCustomsHistory             = "customs_history"
	KeyCustomsReservation         = "customs_id_reservation"
	KeyCustomsContractReservation = "customs_contract_reservation"
	CustomsApproved               = "APPROVED"
	ErrCustomsNotFound            = "ERR_CUSTOMS_NOT_FOUND"
	ErrCustomsApplicationNotFound = "ERR_CUSTOMS_APPLICATION_NOT_FOUND"
	ErrCustomsApplicationExists   = "ERR_CUSTOMS_APPLICATION_ALREADY_EXISTS"
	ErrDeclarationIDReserved      = "ERR_CUSTOMS_ID_RESERVED"
	ErrPendingCustomsApplication  = "ERR_PENDING_CUSTOMS_APPLICATION"
	ErrCustomsFileUnchanged       = "ERR_CUSTOMS_FILE_UNCHANGED"
	ErrCustomsDataUnchanged       = "ERR_CUSTOMS_DATA_UNCHANGED"
	ErrInvalidCustomsStatus       = "ERR_INVALID_CUSTOMS_STATUS"
)

type CustomsInput struct {
	OriginCountry      string `json:"origin_country"`
	HSCode             string `json:"hs_code"`
	DeclarationRemarks string `json:"declaration_remarks"`
	DeclarationPlace   string `json:"declaration_place"`
}
type CustomsBusinessData struct {
	Amount          int64           `json:"amount"`
	Currency        string          `json:"currency"`
	PortOfLoading   string          `json:"port_of_loading"`
	PortOfDischarge string          `json:"port_of_discharge"`
	BLRef           TradeVersionRef `json:"bl_ref"`
	GoodsName       string          `json:"goods_name"`
	GoodsDesc       string          `json:"goods_desc"`
	QuantityUnit    string          `json:"quantity_unit"`
	Quantity        int64           `json:"quantity"`
	CustomsInput
}
type CustomsDeclaration struct {
	ReleaseID       string `json:"release_id"`
	ReleasedAt      int64  `json:"released_at"`
	DeclarationID   string `json:"declaration_id"`
	OrderID         string `json:"order_id"`
	ImporterID      string `json:"importer_id"`
	DocumentID      string `json:"document_id"`
	Status          string `json:"status"`
	ContractVersion int64  `json:"contract_version"`
	Version         int64  `json:"version"`
	Revision        int64  `json:"revision"`
	ApprovedAt      int64  `json:"approved_at"`
	UpdatedAt       int64  `json:"updated_at"`
}
type CustomsApplication struct {
	DocumentFile
	ApplicationID   string `json:"application_id"`
	DeclarationID   string `json:"declaration_id"`
	OrderID         string `json:"order_id"`
	ApplicantID     string `json:"applicant_id"`
	CustomsID       string `json:"customs_id"`
	Status          string `json:"status"`
	ApplyReason     string `json:"apply_reason"`
	ReviewerID      string `json:"reviewer_id"`
	ReviewReason    string `json:"review_reason"`
	WithdrawReason  string `json:"withdraw_reason"`
	ContractVersion int64  `json:"contract_version"`
	BaseVersion     int64  `json:"base_version"`
	ApprovedVersion int64  `json:"approved_version"`
	Revision        int64  `json:"revision"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
	SubmittedAt     int64  `json:"submitted_at"`
	ReviewedAt      int64  `json:"reviewed_at"`
	WithdrawnAt     int64  `json:"withdrawn_at"`
	CustomsBusinessData
	Authority RegulatoryAuthorityRef `json:"authority"`
}
type CustomsVersion struct {
	DeclarationID   string                 `json:"declaration_id"`
	ApplicationID   string                 `json:"application_id"`
	OrderID         string                 `json:"order_id"`
	ImporterID      string                 `json:"importer_id"`
	ReviewerID      string                 `json:"reviewer_id"`
	DocumentID      string                 `json:"document_id"`
	DataHash        string                 `json:"data_hash"`
	TxID            string                 `json:"tx_id"`
	ContractVersion int64                  `json:"contract_version"`
	Version         int64                  `json:"version"`
	DocumentVersion int64                  `json:"document_version"`
	CreatedAt       int64                  `json:"created_at"`
	Authority       RegulatoryAuthorityRef `json:"authority"`
	CustomsBusinessData
	DocumentFile
}
type CreateCustomsApplicationRequest struct {
	BLVersion int64 `json:"bl_version"`
	DocumentFile
	TradeRequestBase
	ApplicationID   string `json:"application_id"`
	DeclarationID   string `json:"declaration_id"`
	CustomsID       string `json:"customs_id"`
	Reason          string `json:"reason"`
	ContractVersion int64  `json:"contract_version"`
	BaseVersion     int64  `json:"base_version"`
	CustomsInput
}
type UpdateCustomsApplicationDraftRequest struct {
	BLVersion int64 `json:"bl_version"`
	DocumentFile
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
	CustomsInput
}
type CustomsApplicationRequest struct {
	ExpectedBLRevision int64 `json:"expected_bl_revision"`
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
}
type CustomsReviewRequest struct {
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
	Reason        string `json:"reason"`
}
type ApproveCustomsApplicationRequest struct {
	ExpectedBLRevision int64 `json:"expected_bl_revision"`
	TradeRevisionRequest
	ApplicationID           string `json:"application_id"`
	DocumentID              string `json:"document_id"`
	Reason                  string `json:"reason"`
	ExpectedCustomsRevision int64  `json:"expected_customs_revision"`
}
