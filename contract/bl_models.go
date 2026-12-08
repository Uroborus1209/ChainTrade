package main

const (
	BLStatusDraft                 = "DRAFT"
	BLStatusWithdrawn             = "WITHDRAWN"
	BLStatusIssued                = "ISSUED"
	BLConfirmationPending         = "PENDING"
	KeyBL                         = "bl_data"
	KeyBLDraft                    = "bl_draft"
	KeyBLVersion                  = "bl_version"
	KeyBLHistory                  = "bl_history"
	KeyOrderBLIndex               = "bl_idx_order"
	KeyOrderBLUnique              = "bl_unique_order"
	KeyContractPendingBLDraft     = "bl_pending_draft"
	KeyBLDocumentUnique           = "bl_unique_document"
	ErrBLNotFound                 = "ERR_BL_NOT_FOUND"
	ErrBLAlreadyExists            = "ERR_BL_ALREADY_EXISTS"
	ErrBLAlreadyIssued            = "ERR_BL_ALREADY_ISSUED"
	ErrPendingBLDraft             = "ERR_PENDING_BL_DRAFT"
	ErrInvalidBLStatus            = "ERR_INVALID_BL_STATUS"
	ErrInvalidBLOnBoardDate       = "ERR_INVALID_BL_ON_BOARD_DATE"
	ErrBLShipmentDeadlineExceeded = "ERR_BL_SHIPMENT_DEADLINE_EXCEEDED"
	ErrBLContractDataMismatch     = "ERR_BL_CONTRACT_DATA_MISMATCH"
	ErrBLDataUnchanged            = "ERR_BL_DATA_UNCHANGED"
)

type BLTransportInput struct {
	VesselName       string   `json:"vessel_name"`
	VoyageNo         string   `json:"voyage_no"`
	PortOfLoading    string   `json:"port_of_loading"`
	PortOfDischarge  string   `json:"port_of_discharge"`
	PlaceOfIssue     string   `json:"place_of_issue"`
	PackageType      string   `json:"package_type"`
	ShippingMarks    string   `json:"shipping_marks"`
	FreightTerm      string   `json:"freight_term"`
	Remarks          string   `json:"remarks"`
	OnBoardDate      int64    `json:"on_board_date"`
	PackageCount     int64    `json:"package_count"`
	GrossWeightGram  int64    `json:"gross_weight_gram"`
	MeasurementCM3   int64    `json:"measurement_cm3"`
	ContainerNumbers []string `json:"container_numbers"`
	SealNumbers      []string `json:"seal_numbers"`
}
type BLBusinessData struct {
	GoodsName    string `json:"goods_name"`
	GoodsDesc    string `json:"goods_desc"`
	QuantityUnit string `json:"quantity_unit"`
	Quantity     int64  `json:"quantity"`
	BLTransportInput
}
type BillOfLading struct {
	BLID               string `json:"bl_id"`
	OrderID            string `json:"order_id"`
	ExporterID         string `json:"exporter_id"`
	ImporterID         string `json:"importer_id"`
	CarrierID          string `json:"carrier_id"`
	BankID             string `json:"bank_id"`
	LCID               string `json:"lc_id"`
	LCBasisHash        string `json:"lc_basis_hash"`
	DocumentID         string `json:"document_id"`
	Status             string `json:"status"`
	ConfirmationStatus string `json:"confirmation_status"`
	ConfirmationReason string `json:"confirmation_reason"`
	HolderID           string `json:"holder_id"`
	PendingAmendmentID string `json:"pending_amendment_id"`
	PendingTransferID  string `json:"pending_transfer_id"`
	PendingSurrenderID string `json:"pending_surrender_id"`
	ContractVersion    int64  `json:"contract_version"`
	LCVersion          int64  `json:"lc_version"`
	ConfirmedAt        int64  `json:"confirmed_at"`
	TransferCount      int64  `json:"transfer_count"`
	Version            int64  `json:"version"`
	Revision           int64  `json:"revision"`
	CreatedAt          int64  `json:"created_at"`
	UpdatedAt          int64  `json:"updated_at"`
	WithdrawnAt        int64  `json:"withdrawn_at"`
	IssuedAt           int64  `json:"issued_at"`
	SurrenderedAt      int64  `json:"surrendered_at"`
	DeliveredAt        int64  `json:"delivered_at"`
}
type BLDraftData struct {
	BLID            string `json:"bl_id"`
	OrderID         string `json:"order_id"`
	ContractVersion int64  `json:"contract_version"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
	BLBusinessData
	DocumentFile
}
type BLVersion struct {
	BLID            string `json:"bl_id"`
	OrderID         string `json:"order_id"`
	ExporterID      string `json:"exporter_id"`
	ImporterID      string `json:"importer_id"`
	CarrierID       string `json:"carrier_id"`
	BankID          string `json:"bank_id"`
	LCID            string `json:"lc_id"`
	LCBasisHash     string `json:"lc_basis_hash"`
	DocumentID      string `json:"document_id"`
	AmendmentID     string `json:"amendment_id"`
	DataHash        string `json:"data_hash"`
	OperatorID      string `json:"operator_id"`
	Operation       string `json:"operation"`
	TxID            string `json:"tx_id"`
	ContractVersion int64  `json:"contract_version"`
	Version         int64  `json:"version"`
	LCVersion       int64  `json:"lc_version"`
	DocumentVersion int64  `json:"document_version"`
	IssuedAt        int64  `json:"issued_at"`
	CreatedAt       int64  `json:"created_at"`
	BLBusinessData
	DocumentFile
}
type BLHistory struct {
	BLID                  string `json:"bl_id"`
	OrderID               string `json:"order_id"`
	Action                string `json:"action"`
	OldStatus             string `json:"old_status"`
	NewStatus             string `json:"new_status"`
	OldConfirmationStatus string `json:"old_confirmation_status"`
	NewConfirmationStatus string `json:"new_confirmation_status"`
	OldHolderID           string `json:"old_holder_id"`
	NewHolderID           string `json:"new_holder_id"`
	OldDataHash           string `json:"old_data_hash"`
	NewDataHash           string `json:"new_data_hash"`
	AmendmentID           string `json:"amendment_id"`
	TransferID            string `json:"transfer_id"`
	SurrenderID           string `json:"surrender_id"`
	OldApplicationStatus  string `json:"old_application_status"`
	NewApplicationStatus  string `json:"new_application_status"`
	OperatorID            string `json:"operator_id"`
	OperatorRole          string `json:"operator_role"`
	Reason                string `json:"reason"`
	RequestID             string `json:"request_id"`
	TxID                  string `json:"tx_id"`
	Revision              int64  `json:"revision"`
	OldVersion            int64  `json:"old_version"`
	NewVersion            int64  `json:"new_version"`
	Timestamp             int64  `json:"timestamp"`
}
type BLRequestBase struct {
	RequestID string `json:"request_id"`
	OrderID   string `json:"order_id"`
	BLID      string `json:"bl_id"`
}
type BLWriteRequest struct {
	ExpectedRevision int64 `json:"expected_revision"`
	BLRequestBase
}
type CreateBLDraftRequest struct {
	ContractVersion int64 `json:"contract_version"`
	BLRequestBase
	BLTransportInput
	DocumentFile
}
type UpdateBLDraftRequest struct {
	BLWriteRequest
	BLTransportInput
	DocumentFile
}
type WithdrawBLDraftRequest struct {
	Reason string `json:"reason"`
	BLWriteRequest
}
type IssueBLRequest struct {
	DocumentID            string `json:"document_id"`
	ExpectedOrderRevision int64  `json:"expected_order_revision"`
	ExpectedLCRevision    int64  `json:"expected_lc_revision"`
	BLWriteRequest
}
type BLOperationResult struct {
	OrderID            string `json:"order_id"`
	BLID               string `json:"bl_id"`
	LCID               string `json:"lc_id"`
	DocumentID         string `json:"document_id"`
	Status             string `json:"status"`
	ConfirmationStatus string `json:"confirmation_status"`
	HolderID           string `json:"holder_id"`
	AmendmentID        string `json:"amendment_id"`
	AmendmentStatus    string `json:"amendment_status"`
	TransferID         string `json:"transfer_id"`
	TransferStatus     string `json:"transfer_status"`
	SurrenderID        string `json:"surrender_id"`
	SurrenderStatus    string `json:"surrender_status"`
	RequestID          string `json:"request_id"`
	TxID               string `json:"tx_id"`
	ContractVersion    int64  `json:"contract_version"`
	LCVersion          int64  `json:"lc_version"`
	Version            int64  `json:"version"`
	Revision           int64  `json:"revision"`
	TransferCount      int64  `json:"transfer_count"`
	AmendmentRevision  int64  `json:"amendment_revision"`
	TransferRevision   int64  `json:"transfer_revision"`
	SurrenderRevision  int64  `json:"surrender_revision"`
	OrderRevision      int64  `json:"order_revision"`
}
