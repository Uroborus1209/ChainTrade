package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

const maxOrderListScan = 500

// ListTradeOrdersRequest 按当前调用者参与的订单索引分页查询。
// Status 为空时不按状态筛选；PageSize 为 0 时使用默认分页大小。
type ListTradeOrdersRequest struct {
	Status   string `json:"status"`
	PageSize int64  `json:"page_size"`
	Cursor   string `json:"cursor"`
}

// ListTradeOrdersResult 订单列表查询结果。
type ListTradeOrdersResult struct {
	Items      []TradeOrder `json:"items"`
	HasMore    bool         `json:"has_more"`
	NextCursor string       `json:"next_cursor"`
}

// orderListCursor 将游标绑定到调用者身份、角色和状态筛选条件。
// Cursor 只是分页位置，不承担授权；每一页仍会重新读取订单并执行权限检查。
type orderListCursor struct {
	IdentityID  string `json:"identity_id"`
	Role        string `json:"role"`
	Status      string `json:"status"`
	LastOrderID string `json:"last_order_id"`
}

func encodeOrderListCursor(cursor orderListCursor) (string, error) {
	data, err := json.Marshal(cursor)
	if err != nil {
		return "", errors.New(ErrJSONEncode)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func decodeOrderListCursor(token string, caller *Identity, status string) (*orderListCursor, error) {
	if token == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	var cursor orderListCursor
	if err := json.Unmarshal(data, &cursor); err != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	if cursor.IdentityID != caller.IdentityID || cursor.Role != caller.Role ||
		cursor.Status != status || validateID(cursor.LastOrderID) != nil {
		return nil, errors.New(ErrInvalidArgument)
	}
	return &cursor, nil
}

func orderListIndexKey(role string) (string, error) {
	switch role {
	case RoleExporter:
		return KeyOrderIdxExporter, nil
	case RoleImporter:
		return KeyOrderIdxImporter, nil
	case RoleCarrier:
		return KeyOrderIdxCarrier, nil
	case RoleBank:
		return KeyOrderIdxBank, nil
	default:
		return "", errors.New(ErrPermissionDenied)
	}
}

func validateOrderListStatus(status string) error {
	if status == "" {
		return nil
	}
	switch status {
	case OrderStatusDraft, OrderStatusSubmitted, OrderStatusPendingConfirmation,
		OrderStatusConfirmed, OrderStatusCompleted, OrderStatusCancelled:
		return nil
	default:
		return errors.New(ErrInvalidArgument)
	}
}

func orderListParticipantID(order *TradeOrder, role string) string {
	switch role {
	case RoleExporter:
		return order.ExporterID
	case RoleImporter:
		return order.ImporterID
	case RoleCarrier:
		return order.CarrierID
	case RoleBank:
		return order.BankID
	default:
		return ""
	}
}

// listTradeOrders 按订单 ID 升序查询当前调用者可读取的订单。
// 每页最多扫描 500 条索引；达到扫描上限时使用最后扫描的订单 ID 续查。
func (c *CrossBorderTradeContract) listTradeOrders() protogo.Response {
	var req ListTradeOrdersRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateOrderListStatus(req.Status); err != nil {
		return sdk.Error(err.Error())
	}
	limit, err := normalizeQueryLimit(req.PageSize)
	if err != nil {
		return sdk.Error(err.Error())
	}

	caller, err := getCallerIdentity()
	if err != nil {
		return sdk.Error(err.Error())
	}
	indexKey, err := orderListIndexKey(caller.Role)
	if err != nil {
		return sdk.Error(err.Error())
	}
	cursor, err := decodeOrderListCursor(req.Cursor, caller, req.Status)
	if err != nil {
		return sdk.Error(err.Error())
	}

	startField := caller.IdentityID + ":"
	if cursor != nil {
		startField = participantIndexField(caller.IdentityID, cursor.LastOrderID)
	}
	limitField := caller.IdentityID + ";"
	iterator, err := newLogicalIterator(indexKey, startField, limitField)
	if err != nil {
		return sdk.Error(ErrStateRead)
	}

	result := ListTradeOrdersResult{Items: make([]TradeOrder, 0)}
	lastScannedOrderID := ""
	scanned := 0
	stopAfterExtraMatch := false

	for iterator.HasNext() {
		if scanned >= maxOrderListScan {
			key, field, value, peekErr := iterator.Next()
			if peekErr != nil {
				_, _ = iterator.Close()
				return sdk.Error(logicalIteratorReadError(peekErr).Error())
			}
			if key != indexKey {
				_, _ = iterator.Close()
				return sdk.Error(ErrStateCorrupted)
			}
			if strings.HasPrefix(field, caller.IdentityID+":") {
				orderID := strings.TrimPrefix(field, caller.IdentityID+":")
				if validateID(orderID) != nil || string(value) != orderID {
					_, _ = iterator.Close()
					return sdk.Error(ErrStateCorrupted)
				}
				result.HasMore = true
			}
			break
		}

		key, field, value, nextErr := iterator.Next()
		if nextErr != nil {
			_, _ = iterator.Close()
			return sdk.Error(logicalIteratorReadError(nextErr).Error())
		}
		if key != indexKey {
			_, _ = iterator.Close()
			return sdk.Error(ErrStateCorrupted)
		}
		prefix := caller.IdentityID + ":"
		if !strings.HasPrefix(field, prefix) {
			break
		}
		orderID := strings.TrimPrefix(field, prefix)
		if validateID(orderID) != nil || string(value) != orderID {
			_, _ = iterator.Close()
			return sdk.Error(ErrStateCorrupted)
		}
		if cursor != nil && orderID <= cursor.LastOrderID {
			continue
		}
		scanned++
		lastScannedOrderID = orderID

		order, loadErr := loadOrder(orderID)
		if loadErr != nil {
			_, _ = iterator.Close()
			if loadErr.Error() == ErrOrderNotFound {
				return sdk.Error(ErrStateCorrupted)
			}
			return sdk.Error(loadErr.Error())
		}
		if orderListParticipantID(order, caller.Role) != caller.IdentityID {
			_, _ = iterator.Close()
			return sdk.Error(ErrStateCorrupted)
		}
		if req.Status != "" && order.Status != req.Status {
			continue
		}
		if permissionErr := requireOrderReadPermission(caller, order); permissionErr != nil {
			if permissionErr.Error() == ErrPermissionDenied {
				continue
			}
			_, _ = iterator.Close()
			return sdk.Error(permissionErr.Error())
		}

		if int64(len(result.Items)) == limit {
			result.HasMore = true
			stopAfterExtraMatch = true
			break
		}
		result.Items = append(result.Items, *order)
	}

	closed, closeErr := iterator.Close()
	if closeErr != nil || !closed {
		return sdk.Error(ErrStateRead)
	}

	if result.HasMore {
		lastOrderID := lastScannedOrderID
		if stopAfterExtraMatch && len(result.Items) > 0 {
			lastOrderID = result.Items[len(result.Items)-1].OrderID
		}
		if lastOrderID == "" {
			return sdk.Error(ErrInternal)
		}
		token, encodeErr := encodeOrderListCursor(orderListCursor{
			IdentityID: caller.IdentityID, Role: caller.Role,
			Status: req.Status, LastOrderID: lastOrderID,
		})
		if encodeErr != nil {
			return sdk.Error(encodeErr.Error())
		}
		result.NextCursor = token
	}

	payload, err := json.Marshal(result)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}
