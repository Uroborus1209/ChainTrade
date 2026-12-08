package main

// ==================== 订单状态 ====================

const (
	OrderStatusDraft               = "DRAFT"
	OrderStatusSubmitted           = "SUBMITTED"
	OrderStatusPendingConfirmation = "PENDING_CONFIRMATION"
	OrderStatusConfirmed           = "CONFIRMED"
	OrderStatusCompleted           = "COMPLETED"
	OrderStatusCancelled           = "CANCELLED"
)

// ==================== 申请状态 ====================

const (
	ApplicationStatusPending  = "PENDING"
	ApplicationStatusApproved = "APPROVED"
	ApplicationStatusRejected = "REJECTED"
)

// ==================== 业务角色 ====================

const (
	RoleExporter  = "EXPORTER"
	RoleImporter  = "IMPORTER"
	RoleCarrier   = "CARRIER"
	RoleBank      = "BANK"
	RoleCustoms   = "CUSTOMS"
	RoleInspector = "INSPECTOR"
	RoleAdmin     = "ADMIN"
	RoleAuditor   = "AUDITOR"
)

// ==================== 组织映射 ====================

const (
	OrgExporter = "wx-org1.chainmaker.org"
	OrgImporter = "wx-org2.chainmaker.org"
	OrgCarrier  = "wx-org3.chainmaker.org"
	OrgBank     = "wx-org4.chainmaker.org"
)

// ==================== 订单存储键 ====================

const (
	KeyOrder                    = "order_data"
	KeyOrderVersion             = "order_version"
	KeyOrderAmendment           = "order_amendment"
	KeyOrderPendingAmendment    = "order_pending_amendment"
	KeyOrderCancellation        = "order_cancellation"
	KeyOrderPendingCancellation = "order_pending_cancellation"
	KeyOrderHistory             = "order_history"
	KeyOrderHistorySeq          = "order_history_seq"

	KeyOrderIdxExporter   = "order_idx_exporter"
	KeyOrderIdxImporter   = "order_idx_importer"
	KeyOrderIdxCarrier    = "order_idx_carrier"
	KeyOrderIdxBank       = "order_idx_bank"
	KeyOrderIdxContractNo = "order_idx_contract_no"

	KeyOrderRequest = "order_request"
)

// ==================== 权限及系统存储键 ====================

const (
	KeyAuthIdentity = "auth_identity"
	KeySystemConfig = "sys_config"
)

// ==================== 订单操作类型 ====================

const (
	OperationCreate           = "CREATE"
	OperationUpdateDraft      = "UPDATE_DRAFT"
	OperationSubmit           = "SUBMIT"
	OperationSendConfirmation = "SEND_CONFIRMATION"
	OperationConfirm          = "CONFIRM"
	OperationReject           = "REJECT"

	OperationProposeAmendment = "PROPOSE_AMENDMENT"
	OperationApproveAmendment = "APPROVE_AMENDMENT"
	OperationRejectAmendment  = "REJECT_AMENDMENT"

	OperationCancelDraft         = "CANCEL_DRAFT"
	OperationProposeCancellation = "PROPOSE_CANCELLATION"
	OperationApproveCancellation = "APPROVE_CANCELLATION"
	OperationRejectCancellation  = "REJECT_CANCELLATION"

	OperationOpenLC   = "OPEN_LC"
	OperationIssueBL  = "ISSUE_BL"
	OperationComplete = "COMPLETE"
)

// ==================== 初始值及格式 ====================

const (
	InitialOrderVersion  int64 = 0
	InitialOrderRevision int64 = 1

	SHA256HexLength = 64

	SequenceFormat = "%019d"

	DefaultQueryLimit = 20
	MaxQueryLimit     = 100
)

// ==================== 身份授权索引 ====================

const (
	KeyAuthIdxIdentityID = "auth_idx_identity_id"
)
