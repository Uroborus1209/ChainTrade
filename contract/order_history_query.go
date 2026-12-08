package main

import (
	"encoding/json"
	"errors"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// GetOrderVersionRequest 查询订单指定的正式版本。
type GetOrderVersionRequest struct {
	OrderID string `json:"order_id"`
	Version int64  `json:"version"`
}

// ListOrderVersionsRequest 分页查询订单正式版本。
// StartVersion 为包含式起始版本；0 表示从第一个正式版本开始。
// Limit 为 0 时使用默认分页大小。
type ListOrderVersionsRequest struct {
	OrderID      string `json:"order_id"`
	StartVersion int64  `json:"start_version"`
	Limit        int64  `json:"limit"`
}

// ListOrderHistoryRequest 分页查询订单操作历史。
// StartSequence 为包含式起始序号；0 表示从第一条历史开始。
// Limit 为 0 时使用默认分页大小。
type ListOrderHistoryRequest struct {
	OrderID       string `json:"order_id"`
	StartSequence int64  `json:"start_sequence"`
	Limit         int64  `json:"limit"`
}

type OrderVersionListResult struct {
	OrderID      string         `json:"order_id"`
	Total        int64          `json:"total"`
	StartVersion int64          `json:"start_version"`
	NextVersion  int64          `json:"next_version"`
	HasMore      bool           `json:"has_more"`
	Items        []OrderVersion `json:"items"`
}

type OrderHistoryListResult struct {
	OrderID       string         `json:"order_id"`
	Total         int64          `json:"total"`
	StartSequence int64          `json:"start_sequence"`
	NextSequence  int64          `json:"next_sequence"`
	HasMore       bool           `json:"has_more"`
	Items         []OrderHistory `json:"items"`
}

func normalizeQueryLimit(limit int64) (int64, error) {
	if limit == 0 {
		return DefaultQueryLimit, nil
	}
	if limit < 1 || limit > MaxQueryLimit {
		return 0, errors.New(ErrInvalidArgument)
	}
	return limit, nil
}

// authorizeOrderQuery 统一执行身份、订单存在性和订单读取权限检查。
func authorizeOrderQuery(orderID string) (*TradeOrder, error) {
	if err := validateID(orderID); err != nil {
		return nil, err
	}
	caller, err := getCallerIdentity()
	if err != nil {
		return nil, err
	}
	order, err := loadOrder(orderID)
	if err != nil {
		return nil, err
	}
	if err := requireOrderReadPermission(caller, order); err != nil {
		return nil, err
	}
	return order, nil
}

// validateOrderVersionRecord 校验正式版本记录的定位字段、快照身份及数据哈希。
func validateOrderVersionRecord(order *TradeOrder, record *OrderVersion, version int64) error {
	if order == nil || record == nil || record.OrderID != order.OrderID || record.Version != version {
		return errors.New(ErrStateCorrupted)
	}
	snapshot := record.OrderData
	if snapshot.OrderID != order.OrderID ||
		snapshot.ContractNo != order.ContractNo ||
		snapshot.ExporterID != order.ExporterID ||
		snapshot.ImporterID != order.ImporterID ||
		snapshot.CarrierID != order.CarrierID ||
		snapshot.BankID != order.BankID {
		return errors.New(ErrStateCorrupted)
	}
	hash, err := hashJSON(snapshot)
	if err != nil {
		return err
	}
	if hash != record.OrderDataHash {
		return errors.New(ErrStateCorrupted)
	}
	return nil
}

// getOrderVersion 查询指定的不可变正式合同版本。
func (c *CrossBorderTradeContract) getOrderVersion() protogo.Response {
	var req GetOrderVersionRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.OrderID); err != nil || req.Version <= 0 {
		return sdk.Error(ErrInvalidArgument)
	}
	order, err := authorizeOrderQuery(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if req.Version > order.Version {
		return sdk.Error(ErrVersionNotFound)
	}
	record, err := loadOrderVersion(req.OrderID, req.Version)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateOrderVersionRecord(order, record, req.Version); err != nil {
		return sdk.Error(err.Error())
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}

// listOrderVersions 按版本号升序分页查询正式合同版本。
func (c *CrossBorderTradeContract) listOrderVersions() protogo.Response {
	var req ListOrderVersionsRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.OrderID); err != nil || req.StartVersion < 0 {
		return sdk.Error(ErrInvalidArgument)
	}
	limit, err := normalizeQueryLimit(req.Limit)
	if err != nil {
		return sdk.Error(err.Error())
	}
	order, err := authorizeOrderQuery(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	start := req.StartVersion
	if start == 0 {
		start = 1
	}
	if start > order.Version+1 {
		return sdk.Error(ErrInvalidArgument)
	}

	result := OrderVersionListResult{
		OrderID: req.OrderID, Total: order.Version, StartVersion: start,
		Items: make([]OrderVersion, 0),
	}
	end := start + limit - 1
	if end < start || end > order.Version {
		end = order.Version
	}
	for version := start; version <= end; version++ {
		record, loadErr := loadOrderVersion(req.OrderID, version)
		if loadErr != nil {
			return sdk.Error(loadErr.Error())
		}
		if validateErr := validateOrderVersionRecord(order, record, version); validateErr != nil {
			return sdk.Error(validateErr.Error())
		}
		result.Items = append(result.Items, *record)
	}
	if len(result.Items) > 0 {
		result.NextVersion = result.Items[len(result.Items)-1].Version + 1
	}
	result.HasMore = result.NextVersion > 0 && result.NextVersion <= order.Version
	payload, err := json.Marshal(result)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}

// validateOrderHistoryRecord 校验历史记录的订单归属、序号及操作类型。
func validateOrderHistoryRecord(orderID string, record *OrderHistory, sequence int64) error {
	if record == nil || record.OrderID != orderID || record.Sequence != sequence {
		return errors.New(ErrStateCorrupted)
	}
	switch record.Operation {
	case OperationCreate, OperationUpdateDraft, OperationSubmit,
		OperationSendConfirmation, OperationConfirm, OperationReject,
		OperationProposeAmendment, OperationApproveAmendment, OperationRejectAmendment,
		OperationCancelDraft, OperationProposeCancellation,
		OperationApproveCancellation, OperationRejectCancellation,
		OperationOpenLC, OperationIssueBL, OperationComplete:
		return nil
	default:
		return errors.New(ErrStateCorrupted)
	}
}

// listOrderHistory 按历史序号升序分页查询订单操作历史。
func (c *CrossBorderTradeContract) listOrderHistory() protogo.Response {
	var req ListOrderHistoryRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.OrderID); err != nil || req.StartSequence < 0 {
		return sdk.Error(ErrInvalidArgument)
	}
	limit, err := normalizeQueryLimit(req.Limit)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if _, err := authorizeOrderQuery(req.OrderID); err != nil {
		return sdk.Error(err.Error())
	}
	total, err := loadHistorySequence(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	start := req.StartSequence
	if start == 0 {
		start = 1
	}
	if start > total+1 {
		return sdk.Error(ErrInvalidArgument)
	}

	result := OrderHistoryListResult{
		OrderID: req.OrderID, Total: total, StartSequence: start,
		Items: make([]OrderHistory, 0),
	}
	end := start + limit - 1
	if end < start || end > total {
		end = total
	}
	for sequence := start; sequence <= end; sequence++ {
		var record OrderHistory
		exists, readErr := readJSONState(
			KeyOrderHistory,
			historyField(req.OrderID, sequence),
			&record,
		)
		if readErr != nil {
			return sdk.Error(readErr.Error())
		}
		if !exists {
			return sdk.Error(ErrStateCorrupted)
		}
		if validateErr := validateOrderHistoryRecord(req.OrderID, &record, sequence); validateErr != nil {
			return sdk.Error(validateErr.Error())
		}
		result.Items = append(result.Items, record)
	}
	if len(result.Items) > 0 {
		result.NextSequence = result.Items[len(result.Items)-1].Sequence + 1
	}
	result.HasMore = result.NextSequence > 0 && result.NextSequence <= total
	payload, err := json.Marshal(result)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}
