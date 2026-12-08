package main

import (
	"encoding/json"
	"errors"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// GetTradeOrderRequest 按订单编号查询订单。
type GetTradeOrderRequest struct {
	OrderID string `json:"order_id"`
}

// GetTradeOrderByContractNoRequest 按合同编号查询订单。
type GetTradeOrderByContractNoRequest struct {
	ContractNo string `json:"contract_no"`
}

// getTradeOrder 查询订单详情。
// 查询结果严格遵循订单当前生命周期状态对应的读取权限。
func (c *CrossBorderTradeContract) getTradeOrder() protogo.Response {
	var req GetTradeOrderRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.OrderID); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}

	order, err := loadOrder(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := requireOrderReadPermission(caller, order); err != nil {
		if err.Error() == ErrPermissionDenied {
			return sdk.Error(ErrOrderNotFound)
		}
		return sdk.Error(err.Error())
	}

	if order.Status == OrderStatusCompleted {
		if _, err = loadTradeFulfillmentContext(order); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		for _, key := range []string{KeyOrderCompletion, KeyDeliveryUniqueOrder} {
			if err = blAbsent(key, order.OrderID, ErrStateCorrupted); err != nil {
				return sdk.Error(err.Error())
			}
		}
		if order.CompletedAt != 0 {
			return sdk.Error(ErrStateCorrupted)
		}
	}
	payload, err := json.Marshal(order)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}

// getTradeOrderByContractNo 通过合同编号索引查询订单详情。
func (c *CrossBorderTradeContract) getTradeOrderByContractNo() protogo.Response {
	var req GetTradeOrderByContractNoRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.ContractNo); err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}

	orderIDBytes, exists, err := readState(
		KeyOrderIdxContractNo,
		req.ContractNo,
	)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if !exists {
		return sdk.Error(ErrOrderNotFound)
	}

	orderID := string(orderIDBytes)
	if err := validateID(orderID); err != nil {
		return sdk.Error(ErrStateCorrupted)
	}

	order, err := loadOrder(orderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if order.ContractNo != req.ContractNo {
		return sdk.Error(ErrStateCorrupted)
	}
	if err := requireOrderReadPermission(caller, order); err != nil {
		if err.Error() == ErrPermissionDenied {
			return sdk.Error(ErrOrderNotFound)
		}
		return sdk.Error(err.Error())
	}

	if order.Status == OrderStatusCompleted {
		if _, err = loadTradeFulfillmentContext(order); err != nil {
			return sdk.Error(err.Error())
		}
	} else {
		for _, key := range []string{KeyOrderCompletion, KeyDeliveryUniqueOrder} {
			if err = blAbsent(key, order.OrderID, ErrStateCorrupted); err != nil {
				return sdk.Error(err.Error())
			}
		}
		if order.CompletedAt != 0 {
			return sdk.Error(ErrStateCorrupted)
		}
	}
	payload, err := json.Marshal(order)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}

// isConfirmedCancellation 判断已取消订单是否来自正式确认后的取消申请。
// 不使用 Version 判断：被拒绝后重新进入草稿的订单仍可能保留历史正式版本。
func isConfirmedCancellation(order *TradeOrder) (bool, error) {
	if order == nil || order.Status != OrderStatusCancelled {
		return false, errors.New(ErrInvalidArgument)
	}

	sequence, err := loadHistorySequence(order.OrderID)
	if err != nil {
		return false, err
	}
	if sequence <= 0 {
		return false, errors.New(ErrStateCorrupted)
	}

	var history OrderHistory
	exists, err := readJSONState(
		KeyOrderHistory,
		historyField(order.OrderID, sequence),
		&history,
	)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, errors.New(ErrStateCorrupted)
	}
	if history.OrderID != order.OrderID ||
		history.Sequence != sequence ||
		history.NewStatus != OrderStatusCancelled {
		return false, errors.New(ErrStateCorrupted)
	}

	return history.Operation == OperationApproveCancellation &&
		history.OldStatus == OrderStatusConfirmed, nil
}
