package main

const (
	ErrInvalidMethod   = "ERR_INVALID_METHOD"
	ErrInvalidArgument = "ERR_INVALID_ARGUMENT"
	ErrNotImplemented  = "ERR_NOT_IMPLEMENTED"
	ErrInternal        = "ERR_INTERNAL"

	ErrPermissionDenied      = "ERR_PERMISSION_DENIED"
	ErrIdentityNotFound      = "ERR_IDENTITY_NOT_FOUND"
	ErrIdentityDisabled      = "ERR_IDENTITY_DISABLED"
	ErrIdentityRead          = "ERR_IDENTITY_READ"
	ErrIdentityAlreadyExists = "ERR_IDENTITY_ALREADY_EXISTS"

	ErrOrderNotFound      = "ERR_ORDER_NOT_FOUND"
	ErrOrderAlreadyExists = "ERR_ORDER_ALREADY_EXISTS"
	ErrContractNoExists   = "ERR_CONTRACT_NO_EXISTS"
	ErrInvalidOrderStatus = "ERR_INVALID_ORDER_STATUS"
	ErrOrderLocked        = "ERR_ORDER_LOCKED"
	ErrOrderDataUnchanged = "ERR_ORDER_DATA_UNCHANGED"

	ErrRevisionConflict     = "ERR_REVISION_CONFLICT"
	ErrVersionConflict      = "ERR_VERSION_CONFLICT"
	ErrVersionNotFound      = "ERR_VERSION_NOT_FOUND"
	ErrVersionAlreadyExists = "ERR_VERSION_ALREADY_EXISTS"

	ErrRequestIDConflict = "ERR_REQUEST_ID_CONFLICT"

	ErrPendingAmendment       = "ERR_PENDING_AMENDMENT"
	ErrAmendmentNotFound      = "ERR_AMENDMENT_NOT_FOUND"
	ErrAmendmentAlreadyExists = "ERR_AMENDMENT_ALREADY_EXISTS"
	ErrInvalidAmendmentStatus = "ERR_INVALID_AMENDMENT_STATUS"

	ErrPendingCancellation       = "ERR_PENDING_CANCELLATION"
	ErrCancellationNotFound      = "ERR_CANCELLATION_NOT_FOUND"
	ErrCancellationAlreadyExists = "ERR_CANCELLATION_ALREADY_EXISTS"
	ErrInvalidCancellationStatus = "ERR_INVALID_CANCELLATION_STATUS"

	ErrInvalidPDFHash   = "ERR_INVALID_PDF_HASH"
	ErrInvalidAmount    = "ERR_INVALID_AMOUNT"
	ErrInvalidQuantity  = "ERR_INVALID_QUANTITY"
	ErrInvalidCurrency  = "ERR_INVALID_CURRENCY"
	ErrInvalidTradeTerm = "ERR_INVALID_TRADE_TERM"

	ErrStateRead      = "ERR_STATE_READ"
	ErrStateWrite     = "ERR_STATE_WRITE"
	ErrStateDelete    = "ERR_STATE_DELETE"
	ErrStateExists    = "ERR_STATE_EXISTS"
	ErrStateCorrupted = "ERR_STATE_CORRUPTED"

	ErrJSONEncode = "ERR_JSON_ENCODE"
	ErrJSONDecode = "ERR_JSON_DECODE"

	ErrTxID        = "ERR_TX_ID"
	ErrTxTimestamp = "ERR_TX_TIMESTAMP"

	ErrIterator = "ERR_ITERATOR"
)
