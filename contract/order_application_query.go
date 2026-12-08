package main

import (
	"encoding/json"
	"errors"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/pb/protogo"
	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// GetOrderCancellationRequest 按取消申请编号查询申请详情。
type GetOrderCancellationRequest struct {
	CancellationID string `json:"cancellation_id"`
}

// GetPendingOrderCancellationRequest 查询订单当前待审核的取消申请。
type GetPendingOrderCancellationRequest struct {
	OrderID string `json:"order_id"`
}

// GetOrderAmendmentRequest 按变更申请编号查询申请详情。
type GetOrderAmendmentRequest struct {
	AmendmentID string `json:"amendment_id"`
}

// GetPendingOrderAmendmentRequest 查询订单当前待审核的变更申请。
type GetPendingOrderAmendmentRequest struct {
	OrderID string `json:"order_id"`
}

func validateApplicationStatus(status string) error {
	switch status {
	case ApplicationStatusPending, ApplicationStatusApproved, ApplicationStatusRejected:
		return nil
	default:
		return errors.New(ErrStateCorrupted)
	}
}

// validateCancellationQueryRecord 校验取消申请与订单、正式版本及参与者的关联。
// 不重新读取申请人/审核人的当前身份状态，避免历史身份被禁用后无法查询历史记录。
func validateCancellationQueryRecord(order *TradeOrder, record *OrderCancellation) error {
	if order == nil || record == nil || record.CancellationID == "" ||
		record.OrderID != order.OrderID {
		return errors.New(ErrStateCorrupted)
	}
	if err := validateApplicationStatus(record.Status); err != nil {
		return err
	}
	if record.ApplicantID != order.ExporterID && record.ApplicantID != order.ImporterID {
		return errors.New(ErrStateCorrupted)
	}
	if record.OrderVersion <= 0 || record.OrderVersion > order.Version {
		return errors.New(ErrStateCorrupted)
	}
	version, err := loadOrderVersion(order.OrderID, record.OrderVersion)
	if err != nil {
		if err.Error() == ErrVersionNotFound {
			return errors.New(ErrStateCorrupted)
		}
		return err
	}
	if err := validateOrderVersionRecord(order, version, record.OrderVersion); err != nil {
		return err
	}
	if record.Status == ApplicationStatusPending {
		if record.ReviewerID != "" || record.ReviewedAt != 0 || record.ReviewedTxID != "" {
			return errors.New(ErrStateCorrupted)
		}
	} else {
		if record.ReviewerID == "" || record.ReviewedAt <= 0 || record.ReviewedTxID == "" {
			return errors.New(ErrStateCorrupted)
		}
		if record.ApplicantID == order.ExporterID {
			if record.ReviewerID != order.ImporterID {
				return errors.New(ErrStateCorrupted)
			}
		} else if record.ReviewerID != order.ExporterID {
			return errors.New(ErrStateCorrupted)
		}
	}
	return nil
}

// validateAmendmentQueryRecord 校验变更申请与订单及参与者的关联。
func validateAmendmentQueryRecord(order *TradeOrder, record *OrderAmendment) error {
	if order == nil || record == nil || record.AmendmentID == "" ||
		record.OrderID != order.OrderID {
		return errors.New(ErrStateCorrupted)
	}
	if err := validateApplicationStatus(record.Status); err != nil {
		return err
	}
	if record.ApplicantID != order.ImporterID {
		return errors.New(ErrStateCorrupted)
	}
	if record.OldVersion <= 0 || record.OldVersion > order.Version {
		return errors.New(ErrStateCorrupted)
	}
	oldVersion, err := loadOrderVersion(order.OrderID, record.OldVersion)
	if err != nil {
		if err.Error() == ErrVersionNotFound {
			return errors.New(ErrStateCorrupted)
		}
		return err
	}
	if err := validateOrderVersionRecord(order, oldVersion, record.OldVersion); err != nil {
		return err
	}
	if err := validateOrderBusinessData(record.NewOrderData); err != nil {
		return errors.New(ErrStateCorrupted)
	}
	if record.Status == ApplicationStatusPending {
		if record.OldVersion != order.Version || record.NewVersion != 0 ||
			record.ReviewerID != "" || record.ReviewedAt != 0 || record.ReviewedTxID != "" {
			return errors.New(ErrStateCorrupted)
		}
	} else {
		if record.ReviewerID != order.ExporterID || record.ReviewedAt <= 0 || record.ReviewedTxID == "" {
			return errors.New(ErrStateCorrupted)
		}
		if record.Status == ApplicationStatusRejected {
			if record.NewVersion != 0 {
				return errors.New(ErrStateCorrupted)
			}
		} else {
			if record.NewVersion != record.OldVersion+1 || record.NewVersion > order.Version {
				return errors.New(ErrStateCorrupted)
			}
			newVersion, err := loadOrderVersion(order.OrderID, record.NewVersion)
			if err != nil {
				if err.Error() == ErrVersionNotFound {
					return errors.New(ErrStateCorrupted)
				}
				return err
			}
			if err := validateOrderVersionRecord(order, newVersion, record.NewVersion); err != nil {
				return err
			}
			if newVersion.Operation != OperationApproveAmendment ||
				newVersion.OperatorID != record.ReviewerID ||
				newVersion.OrderData.OrderBusinessData != record.NewOrderData {
				return errors.New(ErrStateCorrupted)
			}
		}
	}
	return nil
}

func marshalApplicationQueryResult(value interface{}) protogo.Response {
	payload, err := json.Marshal(value)
	if err != nil {
		return sdk.Error(ErrJSONEncode)
	}
	return sdk.Success(payload)
}

// getOrderCancellation 查询指定取消申请。申请人或审核人身份后来被禁用，不影响历史查询。
func (c *CrossBorderTradeContract) getOrderCancellation() protogo.Response {
	var req GetOrderCancellationRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.CancellationID); err != nil {
		return sdk.Error(ErrInvalidArgument)
	}
	record, err := loadOrderCancellation(req.CancellationID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(record.OrderID); err != nil {
		return sdk.Error(ErrStateCorrupted)
	}
	order, err := authorizeOrderQuery(record.OrderID)
	if err != nil {
		if err.Error() == ErrOrderNotFound {
			return sdk.Error(ErrStateCorrupted)
		}
		return sdk.Error(err.Error())
	}
	if err := validateCancellationQueryRecord(order, record); err != nil {
		return sdk.Error(err.Error())
	}
	return marshalApplicationQueryResult(record)
}

// getPendingOrderCancellation 查询订单待审核取消申请；不存在时返回 JSON null。
func (c *CrossBorderTradeContract) getPendingOrderCancellation() protogo.Response {
	var req GetPendingOrderCancellationRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	order, err := authorizeOrderQuery(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	cancellationID, exists, err := getPendingCancellation(order.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if !exists {
		return sdk.Success([]byte("null"))
	}
	if err := validateID(cancellationID); err != nil {
		return sdk.Error(ErrStateCorrupted)
	}
	record, err := loadOrderCancellation(cancellationID)
	if err != nil {
		if err.Error() == ErrCancellationNotFound {
			return sdk.Error(ErrStateCorrupted)
		}
		return sdk.Error(err.Error())
	}
	if record.Status != ApplicationStatusPending || record.OrderID != order.OrderID {
		return sdk.Error(ErrStateCorrupted)
	}
	if err := validateCancellationQueryRecord(order, record); err != nil {
		return sdk.Error(err.Error())
	}
	return marshalApplicationQueryResult(record)
}

// getOrderAmendment 查询指定变更申请。
func (c *CrossBorderTradeContract) getOrderAmendment() protogo.Response {
	var req GetOrderAmendmentRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(req.AmendmentID); err != nil {
		return sdk.Error(ErrInvalidArgument)
	}
	record, err := loadOrderAmendment(req.AmendmentID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if err := validateID(record.OrderID); err != nil {
		return sdk.Error(ErrStateCorrupted)
	}
	order, err := authorizeOrderQuery(record.OrderID)
	if err != nil {
		if err.Error() == ErrOrderNotFound {
			return sdk.Error(ErrStateCorrupted)
		}
		return sdk.Error(err.Error())
	}
	if err := validateAmendmentQueryRecord(order, record); err != nil {
		return sdk.Error(err.Error())
	}
	return marshalApplicationQueryResult(record)
}

// getPendingOrderAmendment 查询订单待审核变更申请；不存在时返回 JSON null。
func (c *CrossBorderTradeContract) getPendingOrderAmendment() protogo.Response {
	var req GetPendingOrderAmendmentRequest
	if err := decodeRequest(&req); err != nil {
		return sdk.Error(err.Error())
	}
	order, err := authorizeOrderQuery(req.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	amendmentID, exists, err := getPendingAmendment(order.OrderID)
	if err != nil {
		return sdk.Error(err.Error())
	}
	if !exists {
		return sdk.Success([]byte("null"))
	}
	if err := validateID(amendmentID); err != nil {
		return sdk.Error(ErrStateCorrupted)
	}
	record, err := loadOrderAmendment(amendmentID)
	if err != nil {
		if err.Error() == ErrAmendmentNotFound {
			return sdk.Error(ErrStateCorrupted)
		}
		return sdk.Error(err.Error())
	}
	if record.Status != ApplicationStatusPending || record.OrderID != order.OrderID {
		return sdk.Error(ErrStateCorrupted)
	}
	if err := validateAmendmentQueryRecord(order, record); err != nil {
		return sdk.Error(err.Error())
	}
	return marshalApplicationQueryResult(record)
}
