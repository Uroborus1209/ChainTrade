package main

const (
	KeyShipment                   = "shipment_data"
	KeyShipmentEvent              = "shipment_event"
	KeyShipmentMilestone          = "shipment_milestone"
	KeyShipmentEventUnique        = "shipment_event_unique"
	KeyShipmentUniqueOrder        = "shipment_unique_order"
	KeyShipmentUniqueBL           = "shipment_unique_bl"
	KeyShipmentOrderWitness       = "shipment_order_witness"
	ShipmentOnBoard               = "ON_BOARD"
	ShipmentDeparted              = "DEPARTED"
	ShipmentInTransit             = "IN_TRANSIT"
	ShipmentArrived               = "ARRIVED"
	ShipmentDelivered             = "DELIVERED"
	ErrShipmentNotFound           = "ERR_SHIPMENT_NOT_FOUND"
	ErrShipmentAlreadyExists      = "ERR_SHIPMENT_ALREADY_EXISTS"
	ErrInvalidShipmentStatus      = "ERR_INVALID_SHIPMENT_STATUS"
	ErrInvalidShipmentEventTime   = "ERR_INVALID_SHIPMENT_EVENT_TIME"
	ErrShipmentEventAlreadyExists = "ERR_SHIPMENT_EVENT_ALREADY_EXISTS"
	ErrShipmentPortMismatch       = "ERR_SHIPMENT_PORT_MISMATCH"
	ErrBLShipmentFactConflict     = "ERR_BL_SHIPMENT_FACT_CONFLICT"
)

type TradeVersionRef struct {
	ID       string `json:"id"`
	Version  int64  `json:"version"`
	DataHash string `json:"data_hash"`
}
type TradeDocumentRef struct {
	DocumentID string `json:"document_id"`
	Version    int64  `json:"version"`
	FileHash   string `json:"file_hash"`
}
type TradeRequestBase struct {
	RequestID string `json:"request_id"`
	OrderID   string `json:"order_id"`
}
type TradeRevisionRequest struct {
	TradeRequestBase
	ExpectedRevision int64 `json:"expected_revision"`
}
type Shipment struct {
	ShipmentID       string          `json:"shipment_id"`
	OrderID          string          `json:"order_id"`
	ContractVersion  int64           `json:"contract_version"`
	BLID             string          `json:"bl_id"`
	CarrierID        string          `json:"carrier_id"`
	ImporterID       string          `json:"importer_id"`
	InitialBLRef     TradeVersionRef `json:"initial_bl_ref"`
	InitialOnBoardAt int64           `json:"initial_on_board_at"`
	Status           string          `json:"status"`
	Revision         int64           `json:"revision"`
	EventCount       int64           `json:"event_count"`
	DepartedAt       int64           `json:"departed_at"`
	ArrivedAt        int64           `json:"arrived_at"`
	DeliveredAt      int64           `json:"delivered_at"`
	LastEventAt      int64           `json:"last_event_at"`
	LastLocation     string          `json:"last_location"`
	CreatedAt        int64           `json:"created_at"`
	UpdatedAt        int64           `json:"updated_at"`
}
type ShipmentEvent struct {
	ShipmentID   string          `json:"shipment_id"`
	EventID      string          `json:"event_id"`
	OrderID      string          `json:"order_id"`
	Sequence     int64           `json:"sequence"`
	Revision     int64           `json:"revision"`
	EventType    string          `json:"event_type"`
	OldStatus    string          `json:"old_status"`
	NewStatus    string          `json:"new_status"`
	EventTime    int64           `json:"event_time"`
	Location     string          `json:"location"`
	Description  string          `json:"description"`
	BLRef        TradeVersionRef `json:"bl_ref"`
	Evidence     *DocumentFile   `json:"evidence,omitempty"`
	OperatorID   string          `json:"operator_id"`
	OperatorRole string          `json:"operator_role"`
	RequestID    string          `json:"request_id"`
	TxID         string          `json:"tx_id"`
	Timestamp    int64           `json:"timestamp"`
	DataHash     string          `json:"data_hash"`
}
type ShipmentEventLocator struct {
	ShipmentID string `json:"shipment_id"`
	Sequence   int64  `json:"sequence"`
}
type CreateShipmentRequest struct {
	TradeRequestBase
	ShipmentID         string `json:"shipment_id"`
	BLID               string `json:"bl_id"`
	EventID            string `json:"event_id"`
	ExpectedBLRevision int64  `json:"expected_bl_revision"`
}
type ShipmentEventRequest struct {
	TradeRevisionRequest
	ShipmentID         string        `json:"shipment_id"`
	EventID            string        `json:"event_id"`
	ExpectedBLRevision int64         `json:"expected_bl_revision,omitempty"`
	EventTime          int64         `json:"event_time"`
	Location           string        `json:"location,omitempty"`
	Description        string        `json:"description,omitempty"`
	Evidence           *DocumentFile `json:"evidence,omitempty"`
}
type TradeOperationResult struct {
	OrderStatus         string `json:"order_status,omitempty"`
	OrderRevision       int64  `json:"order_revision,omitempty"`
	CompletionHash      string `json:"completion_hash,omitempty"`
	SettlementID        string `json:"settlement_id,omitempty"`
	OrderID             string `json:"order_id"`
	ContractVersion     int64  `json:"contract_version"`
	EntityType          string `json:"entity_type"`
	EntityID            string `json:"entity_id"`
	Status              string `json:"status"`
	Version             int64  `json:"version"`
	Revision            int64  `json:"revision"`
	ApplicationID       string `json:"application_id,omitempty"`
	ApplicationStatus   string `json:"application_status,omitempty"`
	ApplicationRevision int64  `json:"application_revision,omitempty"`
	EventID             string `json:"event_id,omitempty"`
	EventDataHash       string `json:"event_data_hash,omitempty"`
	ApplicationDataHash string `json:"application_data_hash,omitempty"`
	EntityDataHash      string `json:"entity_data_hash,omitempty"`
	ReportDataHash      string `json:"report_data_hash,omitempty"`
	ReportID            string `json:"report_id,omitempty"`
	DocumentID          string `json:"document_id,omitempty"`
	ReleaseID           string `json:"release_id,omitempty"`
	DeliveryID          string `json:"delivery_id,omitempty"`
	BLID                string `json:"bl_id,omitempty"`
	BLStatus            string `json:"bl_status,omitempty"`
	BLRevision          int64  `json:"bl_revision,omitempty"`
	ShipmentID          string `json:"shipment_id,omitempty"`
	ShipmentStatus      string `json:"shipment_status,omitempty"`
	ShipmentRevision    int64  `json:"shipment_revision,omitempty"`
	RequestID           string `json:"request_id"`
	TxID                string `json:"tx_id"`
}
