package main

import (
	"log"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sandbox"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// CrossBorderTradeContract 跨境贸易智能合约
type CrossBorderTradeContract struct{}

// InitContract 合约初始化
func (c *CrossBorderTradeContract) InitContract() protogo.Response {
	return sdk.Success([]byte("cross_border_trade init success"))
}

// 校验管理员权限并执行合约兼容升级检查
func (c *CrossBorderTradeContract) UpgradeContract() protogo.Response {
	address, orgID, nativeRole, err := getIdentityTxContext()
	if err != nil {
		return sdk.Error(ErrInternal)
	}
	if _, err = requireAdminIdentityForContext(address, orgID, nativeRole); err != nil {
		return sdk.Error(err.Error())
	}
	return sdk.Success([]byte("cross_border_trade R1 1.1.1 upgrade compatibility check success"))
}

// InvokeContract 合约业务方法分发
func (c *CrossBorderTradeContract) InvokeContract(method string) protogo.Response {
	switch method {
	case "GetLCPresentation", "ListLCPresentations", "GetLCPresentationHistory", "GetLCPresentationEligibility", "GetSettlement", "GetSettlementByOrder", "GetSettlementEligibility", "VerifySettlementHash", "VerifyCommercialInvoiceHash", "GetTradeLifecycleStatus", "GetOrderCompletionEligibility":
		return c.queryPresentation(method)
	case "CreateLCPresentation", "UpdateLCPresentationDraft", "SubmitLCPresentation", "WithdrawLCPresentation", "RejectLCPresentation", "ApproveLCPresentation":
		return c.presentationWrite(method)
	case "GetShipment", "GetShipmentByOrder", "GetShipmentEvent", "ListShipmentEvents", "VerifyShipmentEvidenceHash", "GetInspection", "GetInspectionReport", "ListInspections", "GetInspectionHistory", "VerifyInspectionReportHash", "GetOriginCertificate", "GetOriginByOrder", "GetOriginVersion", "ListOriginVersions", "GetOriginApplication", "ListOriginApplications", "GetOriginHistory", "VerifyOriginHash", "GetCustomsDeclaration", "GetCustomsByOrder", "GetCustomsVersion", "ListCustomsVersions", "GetCustomsApplication", "ListCustomsApplications", "GetCustomsHistory", "VerifyCustomsHash", "GetCustomsRelease", "GetDeliveryReceipt", "GetDeliveryByOrder", "VerifyDeliveryHash", "GetTradeRegulatoryAccess", "ListTradeRegulatoryAccess", "GetTradeRegulatoryHistory", "GetTradeFulfillmentStatus", "GetDeliveryEligibility":
		return c.tradeQuery(method)
	case "DeliverGoods":
		return c.deliverGoods()
	case "RequestInspection", "WithdrawInspection", "ApproveInspection", "RejectInspection":
		return c.inspectionWrite(method)
	case "CreateCustomsApplication", "UpdateCustomsApplicationDraft", "SubmitCustomsApplication", "WithdrawCustomsApplication", "ApproveCustomsApplication", "RejectCustomsApplication":
		return c.customsWrite(method)
	case "ReleaseCustoms":
		return c.releaseCustoms()
	case "CreateOriginApplication", "UpdateOriginApplicationDraft", "SubmitOriginApplication", "WithdrawOriginApplication", "ApproveOriginApplication", "RejectOriginApplication":
		return c.originWrite(method)
	case "CreateShipment", "RecordDeparture", "RecordTransitEvent", "RecordArrival", "RecordShipmentRemark":
		return c.shipmentWrite(method)
	case "GrantTradeRegulatoryAccess", "RevokeTradeRegulatoryAccess":
		return c.tradeGrantWrite(method)
	case "GetBL", "GetBLByOrder", "ListBLDrafts", "GetBLVersion", "ListBLVersions", "GetBLAmendment", "ListBLAmendments", "GetBLTransfer", "ListBLTransfers", "GetBLSurrender", "ListBLSurrenders", "GetBLHistory", "VerifyBLFileHash", "VerifyBLVersionHash":
		return c.queryBL(method)
	case "GrantBLRegulatoryAccess", "RevokeBLRegulatoryAccess":
		return c.blGrantWrite(method)
	case "GetBLRegulatoryAccess", "GetBLRegulatorySummary":
		return c.blRegulatoryQuery(method)

	case "AcceptBL", "ObjectBL", "ProposeBLAmendment", "ApproveBLAmendment", "RejectBLAmendment", "ProposeBLTransfer", "AcceptBLTransfer", "RejectBLTransfer", "WithdrawBLTransfer", "RequestBLSurrender", "ApproveBLSurrender", "RejectBLSurrender", "WithdrawBLSurrender":
		return c.blLifecycle(method)
	case "CreateBLDraft", "UpdateBLDraft", "WithdrawBLDraft", "IssueBL":
		return c.blIssue(method)
	case "GetLCApplication", "ListLCApplications", "GetLCApplicationHistory", "GetLC", "GetLCByOrder", "GetLCVersion", "ListLCVersions", "GetLCAmendment", "ListLCAmendments", "GetLCHistory", "VerifyLCFileHash", "VerifyLCVersionHash":
		return c.queryLC(method)
	case "AcceptLC", "ObjectLC", "ProposeLCAmendment", "ApproveLCAmendment", "RejectLCAmendment", "AcceptLCAmendment", "RejectLCAmendmentByBeneficiary":
		return c.lcAmendment(method)
	case "CreateLCApplication", "UpdateLCApplicationDraft", "SubmitLCApplication", "WithdrawLCApplication", "ApproveLCApplication", "RejectLCApplication":
		return c.lcApplication(method)


	case "GetDocument", "GetDocumentVersion", "ListDocumentVersions", "ListOrderDocuments", "GetDocumentHistory", "VerifyDocumentHash":
		return c.queryDocument(method)

	case "ApproveDocument", "RejectDocument":
		return c.reviewDocument(method)
	case "CreateDocument":
		return c.createDocument()
	case "UpdateDocumentDraft", "SubmitDocument", "CreateDocumentVersion":
		return c.mutateDocument(method)

	case "GetContractInfo":
		return c.getContractInfo()


	case "InitializeAdmin":
		return c.initializeAdmin()

	case "GetCallerInfo":
		return c.getCallerInfo()

	case "RegisterIdentity":
		return c.registerIdentity()

	case "GetIdentity":
		return c.getIdentity()

	case "EnableIdentity":
		return c.enableIdentity()

	case "DisableIdentity":
		return c.disableIdentity()


	case "CreateTradeOrder":
		return c.createTradeOrder()

	case "UpdateDraftOrder":
		return c.updateDraftOrder()

	case "ProposeOrderAmendment":
		return c.proposeOrderAmendment()

	case "ApproveOrderAmendment":
		return c.approveOrderAmendment()

	case "RejectOrderAmendment":
		return c.rejectOrderAmendment()

	case "SubmitTradeOrder":
		return c.submitTradeOrder()

	case "SendOrderForConfirmation":
		return c.sendOrderForConfirmation()

	case "ConfirmTradeOrder":
		return c.confirmTradeOrder()

	case "RejectTradeOrder":
		return c.rejectTradeOrder()

	case "CancelDraftOrder":
		return c.cancelDraftOrder()

	case "ApproveOrderCancellation":
		return c.approveOrderCancellation()
	case "RejectOrderCancellation":
		return c.rejectOrderCancellation()

	case "ProposeOrderCancellation":
		return c.proposeOrderCancellation()


	case "GetTradeOrder":
		return c.getTradeOrder()

	case "GetTradeOrderByContractNo":
		return c.getTradeOrderByContractNo()

	case "ListTradeOrders":
		return c.listTradeOrders()

	case "GetOrderVersion":
		return c.getOrderVersion()

	case "ListOrderVersions":
		return c.listOrderVersions()

	case "ListOrderHistory":
		return c.listOrderHistory()


	case "GetOrderCancellation":
		return c.getOrderCancellation()

	case "GetPendingOrderCancellation":
		return c.getPendingOrderCancellation()

	case "GetOrderAmendment":
		return c.getOrderAmendment()

	case "GetPendingOrderAmendment":
		return c.getPendingOrderAmendment()


	default:
		return sdk.Error(ErrInvalidMethod)
	}
}

// getContractInfo 查询合约基础信息
func (c *CrossBorderTradeContract) getContractInfo() protogo.Response {
	return sdk.Success([]byte(
		`{"contract_name":"CrossBorderTradeContractR1","version":"1.1.1","stage":"trade_settlement_and_order_completion"}`,
	))
}

// main 合约程序入口
func main() {
	if err := sandbox.Start(new(CrossBorderTradeContract)); err != nil {
		log.Fatal(err)
	}
}
