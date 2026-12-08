package chain

import (
	"bytes"
	"chainmaker.org/chainmaker/pb-go/v2/common"
	sdk "chainmaker.org/chainmaker/sdk-go/v2"
	"chainmaker.org/chainmaker/sdk-go/v2/utils"
	"cross_border_trade_app/internal/config"
	"encoding/pem"
	"errors"
	"sort"
)

type sdkTransport struct{ client *sdk.ChainClient }

func SDKFactory(b config.Binding) (Transport, error) {
	if !Available() {
		return nil, errors.New("insufficient available memory")
	}
	cl, e := sdk.NewChainClient(sdk.WithConfPath(b.Path))
	if e != nil {
		return nil, e
	}
	if e = cl.DisableCertHash(); e != nil {
		_ = cl.Stop()
		return nil, e
	}
	return &sdkTransport{cl}, nil
}
func (s *sdkTransport) Query(method string, args map[string][]byte) (Response, error) {
	var out Response
	if !Available() {
		return out, errors.New("insufficient available memory")
	}
	switch method {
	case "GetDeliveryReceipt", "GetDeliveryByOrder", "VerifyDeliveryHash", "GetDeliveryEligibility", "GetTradeLifecycleStatus", "GetOrderCompletionEligibility", "GetLCPresentation", "ListLCPresentations", "GetLCPresentationHistory", "GetLCPresentationEligibility", "VerifyCommercialInvoiceHash", "GetSettlement", "GetSettlementByOrder", "GetSettlementEligibility", "VerifySettlementHash", "GetCustomsDeclaration", "GetCustomsByOrder", "GetCustomsVersion", "ListCustomsVersions", "GetCustomsApplication", "ListCustomsApplications", "GetCustomsHistory", "VerifyCustomsHash", "GetCustomsRelease", "GetTradeFulfillmentStatus", "GetInspection", "GetInspectionReport", "ListInspections", "GetInspectionHistory", "VerifyInspectionReportHash", "GetOriginCertificate", "GetOriginByOrder", "GetOriginVersion", "ListOriginVersions", "GetOriginApplication", "ListOriginApplications", "GetOriginHistory", "VerifyOriginHash", "GetBLRegulatoryAccess", "GetBLRegulatorySummary", "GetTradeRegulatoryAccess", "ListTradeRegulatoryAccess", "GetTradeRegulatoryHistory", "GetShipment", "GetShipmentByOrder", "GetShipmentEvent", "ListShipmentEvents", "VerifyShipmentEvidenceHash", "GetCallerInfo", "GetContractInfo", "GetIdentity", "GetTradeOrder", "ListTradeOrders", "ListOrderHistory", "GetTradeOrderByContractNo", "GetOrderVersion", "ListOrderVersions", "GetOrderAmendment", "GetPendingOrderAmendment", "GetOrderCancellation", "GetPendingOrderCancellation", "GetDocument", "GetDocumentVersion", "ListDocumentVersions", "ListOrderDocuments", "GetDocumentHistory", "VerifyDocumentHash", "GetLCApplication", "GetLCApplicationHistory", "ListLCApplications", "GetLC", "GetLCByOrder", "GetLCVersion", "ListLCVersions", "GetLCAmendment", "ListLCAmendments", "GetLCHistory", "VerifyLCFileHash", "VerifyLCVersionHash", "GetBL", "GetBLByOrder", "ListBLDrafts", "GetBLVersion", "ListBLVersions", "GetBLAmendment", "ListBLAmendments", "GetBLHistory", "VerifyBLFileHash", "VerifyBLVersionHash", "GetBLTransfer", "ListBLTransfers", "GetBLSurrender", "ListBLSurrenders":
	default:
		return out, errors.New("query not allowed")
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	kv := make([]*common.KeyValuePair, 0, len(keys))
	for _, k := range keys {
		kv = append(kv, &common.KeyValuePair{Key: k, Value: args[k]})
	}
	r, e := s.client.QueryContract(config.Contract, method, kv, 60)
	if r == nil {
		return out, e
	}
	out.Code = int32(r.Code)
	out.TxID = r.TxId
	if r.ContractResult != nil {
		out.HasContract = true
		out.ContractCode = int32(r.ContractResult.Code)
		out.Result = append([]byte(nil), r.ContractResult.Result...)
		out.Gas = uint64(r.ContractResult.GasUsed)
	}
	return out, e
}
func (s *sdkTransport) Close() error { return s.client.Stop() }

// submitOrder：提交订单并核验链上结果。
func (s *sdkTransport) submitOrder(method, txID string, payload []byte) error {
	if !Available() || !txPattern.MatchString(txID) {
		return ErrTransport
	}
	if _, ok := orderMethods[method]; !ok && !IsDocumentMethod(method) && !IsLCMethod(method) && !IsBLMethod(method) && !IsGrantMethod(method) && !IsShipmentMethod(method) && !IsInspectionOriginMethod(method) && !IsCustomsMethod(method) && !IsPresentationMethod(method) && !IsDeliveryMethod(method) {
		return ErrProtocol
	}
	r, e := s.client.InvokeContract(config.Contract, method, txID, []*common.KeyValuePair{{Key: "data", Value: payload}}, 60, true)
	if e != nil || r == nil || r.TxId != txID || r.Code != 0 {
		return ErrUnconfirmed
	}
	return nil
}
func certDER(raw []byte) []byte {
	if block, rest := pem.Decode(raw); block != nil && block.Type == "CERTIFICATE" && len(bytes.TrimSpace(rest)) == 0 {
		return block.Bytes
	}
	return nil
}
func (s *sdkTransport) committedOrder(method, txID string, payload []byte, org string) (Response, error) {
	var out Response
	if !Available() || !txPattern.MatchString(txID) {
		return out, ErrTransport
	}
	if _, ok := orderMethods[method]; !ok && !IsDocumentMethod(method) && !IsLCMethod(method) && !IsBLMethod(method) && !IsGrantMethod(method) && !IsShipmentMethod(method) && !IsInspectionOriginMethod(method) && !IsCustomsMethod(method) && !IsPresentationMethod(method) && !IsDeliveryMethod(method) {
		return out, ErrProtocol
	}
	info, e := s.client.GetTxByTxId(txID)
	if e != nil || info == nil || info.BlockHeight == 0 || info.Transaction == nil {
		return out, ErrUnconfirmed
	}
	tx := info.Transaction
	p := tx.Payload
	if p == nil || p.TxId != txID || p.ChainId != "chain1" || p.ContractName != config.Contract || p.Method != method || p.TxType.String() != "INVOKE_CONTRACT" || len(p.Parameters) != 1 || p.Parameters[0] == nil || p.Parameters[0].Key != "data" || !bytes.Equal(p.Parameters[0].Value, payload) || tx.Sender == nil || tx.Sender.Signer == nil || tx.Result == nil || tx.Result.ContractResult == nil {
		return out, ErrUnconfirmed
	}
	signer := tx.Sender.Signer
	local := certDER(s.client.GetCertPEM())
	remote := certDER(signer.MemberInfo)
	same := signer.MemberType.String() == "CERT" && len(local) > 0 && (bytes.Equal(local, remote) || bytes.Equal(local, signer.MemberInfo))
	if signer.MemberType.String() == "CERT_HASH" {
		h, err := s.client.GetCertHash()
		same = err == nil && len(h) > 0 && bytes.Equal(h, signer.MemberInfo)
	}
	if signer.OrgId != org || !same {
		return out, ErrUnconfirmed
	}
	r := tx.Result
	out = Response{TxID: txID, Code: int32(r.Code), ContractCode: int32(r.ContractResult.Code), HasContract: true, Result: bytes.Clone(r.ContractResult.Result), Gas: uint64(r.ContractResult.GasUsed)}
	return out, nil
}

func NewTxID() string { return utils.GetRandTxId() }
