package main

const (
	KeyInspection                    = "inspection_application"
	KeyInspectionReport              = "inspection_report"
	KeyInspectionPending             = "inspection_pending"
	KeyInspectionPassed              = "inspection_passed"
	KeyInspectionIndex               = "inspection_idx_contract"
	KeyInspectionHistory             = "inspection_history"
	InspectionPending                = "PENDING"
	InspectionPassed                 = "PASSED"
	InspectionFailed                 = "FAILED"
	InspectionWithdrawn              = "WITHDRAWN"
	ErrInspectionNotFound            = "ERR_INSPECTION_NOT_FOUND"
	ErrPendingInspection             = "ERR_PENDING_INSPECTION"
	ErrInspectionAlreadyPassed       = "ERR_INSPECTION_ALREADY_PASSED"
	ErrInspectionNotPassed           = "ERR_INSPECTION_NOT_PASSED"
	ErrInspectionQuantityMismatch    = "ERR_INSPECTION_QUANTITY_MISMATCH"
	ErrInspectionAlreadyExists       = "ERR_INSPECTION_ALREADY_EXISTS"
	ErrInspectionReportAlreadyExists = "ERR_INSPECTION_REPORT_ALREADY_EXISTS"
	ErrInvalidInspectionStatus       = "ERR_INVALID_INSPECTION_STATUS"
	ErrBLInspectionFactConflict      = "ERR_BL_INSPECTION_FACT_CONFLICT"
	KeyOrigin                        = "origin_data"
	KeyOriginVersion                 = "origin_version"
	KeyOriginApplication             = "origin_application"
	KeyOriginUniqueContract          = "origin_unique_contract"
	KeyOriginPending                 = "origin_pending"
	KeyOriginIndex                   = "origin_idx_contract"
	KeyOriginDocumentUnique          = "origin_document_unique"
	KeyOriginAppHistory              = "origin_app_history"
	KeyOriginHistory                 = "origin_history"
	KeyOriginReservation             = "origin_id_reservation"
	KeyOriginContractReservation     = "origin_contract_reservation"
	OriginIssued                     = "ISSUED"
	TradeApplicationDraft            = "DRAFT"
	TradeApplicationPending          = "PENDING_REVIEW"
	TradeApplicationApproved         = "APPROVED"
	TradeApplicationRejected         = "REJECTED"
	TradeApplicationWithdrawn        = "WITHDRAWN"
	ErrOriginNotFound                = "ERR_ORIGIN_NOT_FOUND"
	ErrOriginApplicationNotFound     = "ERR_ORIGIN_APPLICATION_NOT_FOUND"
	ErrOriginApplicationExists       = "ERR_ORIGIN_APPLICATION_ALREADY_EXISTS"
	ErrOriginIDReserved              = "ERR_ORIGIN_ID_RESERVED"
	ErrPendingOriginApplication      = "ERR_PENDING_ORIGIN_APPLICATION"
	ErrOriginFileUnchanged           = "ERR_ORIGIN_FILE_UNCHANGED"
	ErrOriginDataUnchanged           = "ERR_ORIGIN_DATA_UNCHANGED"
	ErrInvalidOriginStatus           = "ERR_INVALID_ORIGIN_STATUS"
)

type InspectionApplication struct {
	InspectionID    string `json:"inspection_id"`
	OrderID         string `json:"order_id"`
	ShipmentID      string `json:"shipment_id"`
	BLID            string `json:"blid"`
	ApplicantID     string `json:"applicant_id"`
	InspectorID     string `json:"inspector_id"`
	GoodsName       string `json:"goods_name"`
	QuantityUnit    string `json:"quantity_unit"`
	Status          string `json:"status"`
	ApplyReason     string `json:"apply_reason"`
	ReportID        string `json:"report_id"`
	WithdrawReason  string `json:"withdraw_reason"`
	ContractVersion int64  `json:"contract_version"`
	Quantity        int64  `json:"quantity"`
	Revision        int64  `json:"revision"`
	AppliedAt       int64  `json:"applied_at"`
	WithdrawnAt     int64  `json:"withdrawn_at"`
	UpdatedAt       int64  `json:"updated_at"`
}
type InspectionReport struct {
	ReportID          string                 `json:"report_id"`
	InspectionID      string                 `json:"inspection_id"`
	OrderID           string                 `json:"order_id"`
	ShipmentID        string                 `json:"shipment_id"`
	InspectorID       string                 `json:"inspector_id"`
	GoodsName         string                 `json:"goods_name"`
	QuantityUnit      string                 `json:"quantity_unit"`
	Result            string                 `json:"result"`
	InspectionPlace   string                 `json:"inspection_place"`
	Findings          string                 `json:"findings"`
	DataHash          string                 `json:"data_hash"`
	TxID              string                 `json:"tx_id"`
	ContractVersion   int64                  `json:"contract_version"`
	ExpectedQuantity  int64                  `json:"expected_quantity"`
	InspectedQuantity int64                  `json:"inspected_quantity"`
	InspectionTime    int64                  `json:"inspection_time"`
	CreatedAt         int64                  `json:"created_at"`
	BLRef             TradeVersionRef        `json:"bl_ref"`
	Authority         RegulatoryAuthorityRef `json:"authority"`
	DocumentFile
}
type RequestInspectionRequest struct {
	TradeRequestBase
	InspectionID             string `json:"inspection_id"`
	ShipmentID               string `json:"shipment_id"`
	InspectorID              string `json:"inspector_id"`
	Reason                   string `json:"reason"`
	ExpectedShipmentRevision int64  `json:"expected_shipment_revision"`
}
type WithdrawInspectionRequest struct {
	TradeRevisionRequest
	InspectionID string `json:"inspection_id"`
	Reason       string `json:"reason"`
}
type InspectionReviewRequest struct {
	TradeRevisionRequest
	InspectionID       string `json:"inspection_id"`
	ReportID           string `json:"report_id"`
	InspectionPlace    string `json:"inspection_place"`
	Findings           string `json:"findings"`
	ExpectedBLRevision int64  `json:"expected_bl_revision"`
	InspectedQuantity  int64  `json:"inspected_quantity"`
	InspectionTime     int64  `json:"inspection_time"`
	DocumentFile
}
type OriginInput struct {
	OriginCountry   string `json:"origin_country"`
	OriginCriterion string `json:"origin_criterion"`
	OriginStatement string `json:"origin_statement"`
}
type OriginBusinessData struct {
	GoodsName    string `json:"goods_name"`
	GoodsDesc    string `json:"goods_desc"`
	QuantityUnit string `json:"quantity_unit"`
	Quantity     int64  `json:"quantity"`
	OriginInput
}
type OriginCertificate struct {
	OriginID        string `json:"origin_id"`
	OrderID         string `json:"order_id"`
	ExporterID      string `json:"exporter_id"`
	ImporterID      string `json:"importer_id"`
	DocumentID      string `json:"document_id"`
	Status          string `json:"status"`
	ContractVersion int64  `json:"contract_version"`
	Version         int64  `json:"version"`
	Revision        int64  `json:"revision"`
	IssuedAt        int64  `json:"issued_at"`
	UpdatedAt       int64  `json:"updated_at"`
}
type OriginApplication struct {
	ApplicationID   string `json:"application_id"`
	OriginID        string `json:"origin_id"`
	OrderID         string `json:"order_id"`
	ApplicantID     string `json:"applicant_id"`
	InspectorID     string `json:"inspector_id"`
	Status          string `json:"status"`
	ApplyReason     string `json:"apply_reason"`
	ReviewerID      string `json:"reviewer_id"`
	ReviewReason    string `json:"review_reason"`
	WithdrawReason  string `json:"withdraw_reason"`
	ContractVersion int64  `json:"contract_version"`
	BaseVersion     int64  `json:"base_version"`
	IssuedVersion   int64  `json:"issued_version"`
	Revision        int64  `json:"revision"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
	SubmittedAt     int64  `json:"submitted_at"`
	ReviewedAt      int64  `json:"reviewed_at"`
	WithdrawnAt     int64  `json:"withdrawn_at"`
	OriginBusinessData
	Authority RegulatoryAuthorityRef `json:"authority"`
}
type OriginVersion struct {
	OriginID        string                 `json:"origin_id"`
	ApplicationID   string                 `json:"application_id"`
	OrderID         string                 `json:"order_id"`
	ExporterID      string                 `json:"exporter_id"`
	ImporterID      string                 `json:"importer_id"`
	IssuerID        string                 `json:"issuer_id"`
	DocumentID      string                 `json:"document_id"`
	DataHash        string                 `json:"data_hash"`
	TxID            string                 `json:"tx_id"`
	ContractVersion int64                  `json:"contract_version"`
	Version         int64                  `json:"version"`
	DocumentVersion int64                  `json:"document_version"`
	CreatedAt       int64                  `json:"created_at"`
	Authority       RegulatoryAuthorityRef `json:"authority"`
	OriginBusinessData
	DocumentFile
}
type CreateOriginApplicationRequest struct {
	TradeRequestBase
	ApplicationID   string `json:"application_id"`
	OriginID        string `json:"origin_id"`
	InspectorID     string `json:"inspector_id"`
	Reason          string `json:"reason"`
	ContractVersion int64  `json:"contract_version"`
	BaseVersion     int64  `json:"base_version"`
	OriginInput
}
type UpdateOriginApplicationDraftRequest struct {
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
	OriginInput
}
type OriginApplicationRequest struct {
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
}
type OriginReviewRequest struct {
	TradeRevisionRequest
	ApplicationID string `json:"application_id"`
	Reason        string `json:"reason"`
}
type ApproveOriginApplicationRequest struct {
	TradeRevisionRequest
	ApplicationID          string `json:"application_id"`
	DocumentID             string `json:"document_id"`
	Reason                 string `json:"reason"`
	ExpectedOriginRevision int64  `json:"expected_origin_revision"`
	DocumentFile
}
type TradeEntityHistory struct {
	EntityType      string `json:"entity_type"`
	EntityID        string `json:"entity_id"`
	OrderID         string `json:"order_id"`
	Action          string `json:"action"`
	OldStatus       string `json:"old_status"`
	NewStatus       string `json:"new_status"`
	OldDataHash     string `json:"old_data_hash"`
	NewDataHash     string `json:"new_data_hash"`
	RelatedID       string `json:"related_id"`
	OperatorID      string `json:"operator_id"`
	OperatorRole    string `json:"operator_role"`
	Reason          string `json:"reason"`
	RequestID       string `json:"request_id"`
	TxID            string `json:"tx_id"`
	ContractVersion int64  `json:"contract_version"`
	Revision        int64  `json:"revision"`
	OldVersion      int64  `json:"old_version"`
	NewVersion      int64  `json:"new_version"`
	Timestamp       int64  `json:"timestamp"`
}
