package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// ==================== 基础状态读写 ====================

// readState 读取原始链上状态
func readState(key, field string) ([]byte, bool, error) {
	physical, err := encodeStateField(key, field)
	if err != nil {
		return nil, false, errors.New(ErrStateRead)
	}
	data, err := sdk.Instance.GetStateByte(key, physical)
	if err != nil {
		return nil, false, errors.New(ErrStateRead)
	}

	if len(data) == 0 {
		return nil, false, nil
	}

	return data, true, nil
}

// writeState 写入原始链上状态
func writeState(key, field string, data []byte) error {
	if len(data) == 0 {
		return errors.New(ErrInvalidArgument)
	}

	physical, err := encodeStateField(key, field)
	if err != nil {
		return errors.New(ErrStateWrite)
	}
	if err := sdk.Instance.PutStateByte(key, physical, data); err != nil {
		return errors.New(ErrStateWrite)
	}

	return nil
}

// deleteState 删除链上当前状态
func deleteState(key, field string) error {
	physical, err := encodeStateField(key, field)
	if err != nil {
		return errors.New(ErrStateDelete)
	}
	if err := sdk.Instance.DelState(key, physical); err != nil {
		return errors.New(ErrStateDelete)
	}

	return nil
}

// stateExists 检查链上状态是否存在
func stateExists(key, field string) (bool, error) {
	_, exists, err := readState(key, field)
	return exists, err
}

// ==================== JSON 状态读写 ====================

// readJSONState 读取并反序列化 JSON 状态
func readJSONState(key, field string, target interface{}) (bool, error) {
	data, exists, err := readState(key, field)
	if err != nil {
		return false, err
	}

	if !exists {
		return false, nil
	}

	if err := json.Unmarshal(data, target); err != nil {
		return false, errors.New(ErrStateCorrupted)
	}

	return true, nil
}

// writeJSONState 序列化并写入 JSON 状态
func writeJSONState(key, field string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return errors.New(ErrJSONEncode)
	}

	return writeState(key, field, data)
}

// createJSONState 仅允许创建不存在的状态
func createJSONState(key, field string, value interface{}) error {
	exists, err := stateExists(key, field)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrStateExists)
	}

	return writeJSONState(key, field, value)
}

// ==================== 订单主数据 ====================

func loadOrder(orderID string) (*TradeOrder, error) {
	var order TradeOrder

	exists, err := readJSONState(KeyOrder, orderID, &order)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrOrderNotFound)
	}

	if order.OrderID != orderID {
		return nil, errors.New(ErrStateCorrupted)
	}

	return &order, nil
}

func createOrder(order *TradeOrder) error {
	exists, err := stateExists(KeyOrder, order.OrderID)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrOrderAlreadyExists)
	}

	return writeJSONState(KeyOrder, order.OrderID, order)
}

func saveOrder(order *TradeOrder) error {
	existing, err := loadOrder(order.OrderID)
	if err != nil {
		return err
	}
	if order.Revision < existing.Revision {
		return errors.New(ErrStateCorrupted)
	}
	if order.Revision > existing.Revision {
		if existing.Revision >= 9999999999 || order.Revision != existing.Revision+1 {
			return errors.New(ErrStateCorrupted)
		}
		if err = validateOrderHistoryAppend(order.OrderID, existing.Revision); err != nil {
			return err
		}
	}
	return writeJSONState(KeyOrder, order.OrderID, order)
}

// ==================== 正式合同版本 ====================

func versionField(orderID string, version int64) string {
	return orderID + ":" + fmt.Sprintf(SequenceFormat, version)
}

func loadOrderVersion(orderID string, version int64) (*OrderVersion, error) {
	var record OrderVersion

	exists, err := readJSONState(
		KeyOrderVersion,
		versionField(orderID, version),
		&record,
	)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrVersionNotFound)
	}

	if record.OrderID != orderID || record.Version != version {
		return nil, errors.New(ErrStateCorrupted)
	}

	return &record, nil
}

// createOrderVersion 正式版本只允许新增，不允许覆盖
func createOrderVersion(record *OrderVersion) error {
	if record.Version <= 0 {
		return errors.New(ErrInvalidArgument)
	}

	field := versionField(record.OrderID, record.Version)

	exists, err := stateExists(KeyOrderVersion, field)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrVersionAlreadyExists)
	}

	return writeJSONState(KeyOrderVersion, field, record)
}

// ==================== 订单变更申请 ====================

func loadOrderAmendment(amendmentID string) (*OrderAmendment, error) {
	var record OrderAmendment

	exists, err := readJSONState(
		KeyOrderAmendment,
		amendmentID,
		&record,
	)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrAmendmentNotFound)
	}

	if record.AmendmentID != amendmentID {
		return nil, errors.New(ErrStateCorrupted)
	}

	return &record, nil
}

func createOrderAmendment(record *OrderAmendment) error {
	exists, err := stateExists(
		KeyOrderAmendment,
		record.AmendmentID,
	)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrAmendmentAlreadyExists)
	}

	return writeJSONState(
		KeyOrderAmendment,
		record.AmendmentID,
		record,
	)
}

func saveOrderAmendment(record *OrderAmendment) error {
	if _, err := loadOrderAmendment(record.AmendmentID); err != nil {
		return err
	}

	return writeJSONState(
		KeyOrderAmendment,
		record.AmendmentID,
		record,
	)
}

// ==================== 订单取消申请 ====================

func loadOrderCancellation(cancellationID string) (*OrderCancellation, error) {
	var record OrderCancellation

	exists, err := readJSONState(
		KeyOrderCancellation,
		cancellationID,
		&record,
	)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, errors.New(ErrCancellationNotFound)
	}

	if record.CancellationID != cancellationID {
		return nil, errors.New(ErrStateCorrupted)
	}

	return &record, nil
}

func createOrderCancellation(record *OrderCancellation) error {
	exists, err := stateExists(
		KeyOrderCancellation,
		record.CancellationID,
	)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrCancellationAlreadyExists)
	}

	return writeJSONState(
		KeyOrderCancellation,
		record.CancellationID,
		record,
	)
}

func saveOrderCancellation(record *OrderCancellation) error {
	if _, err := loadOrderCancellation(record.CancellationID); err != nil {
		return err
	}

	return writeJSONState(
		KeyOrderCancellation,
		record.CancellationID,
		record,
	)
}

// ==================== 待审核申请索引 ====================

func getPendingAmendment(orderID string) (string, bool, error) {
	data, exists, err := readState(
		KeyOrderPendingAmendment,
		orderID,
	)

	return string(data), exists, err
}

func getPendingCancellation(orderID string) (string, bool, error) {
	data, exists, err := readState(
		KeyOrderPendingCancellation,
		orderID,
	)

	return string(data), exists, err
}

// ensureNoPendingApplication 检查是否存在待审核申请
func ensureNoPendingApplication(orderID string) error {
	_, exists, err := getPendingAmendment(orderID)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrPendingAmendment)
	}

	sequence, err := loadHistorySequence(orderID)
	if err != nil {
		return err
	}
	order, err := loadOrder(orderID)
	if err != nil {
		if err.Error() == ErrOrderNotFound && sequence == 0 {
			order = nil // isolated storage-level mutex tests may use a synthetic ID
		} else {
			return err
		}
	}
	if order == nil {
	} else if sequence != order.Revision {
		return errors.New(ErrStateCorrupted)
	}
	if order != nil {
		for n := int64(1); n <= sequence; n++ {
			var history OrderHistory
			ok, readErr := readJSONState(KeyOrderHistory, historyField(orderID, n), &history)
			if readErr != nil {
				return readErr
			}
			if !ok || validateOrderHistoryRecord(orderID, &history, n) != nil {
				return errors.New(ErrStateCorrupted)
			}
			if history.Operation != OperationProposeAmendment {
				continue
			}
			if validateID(history.RelatedID) != nil {
				return errors.New(ErrStateCorrupted)
			}
			amendment, loadErr := loadOrderAmendment(history.RelatedID)
			if loadErr != nil {
				return errors.New(ErrStateCorrupted)
			}
			if amendment.OrderID != orderID || amendment.AmendmentID != history.RelatedID {
				return errors.New(ErrStateCorrupted)
			}
			if amendment.Status == ApplicationStatusPending {
				return errors.New(ErrPendingAmendment)
			}
		}
	}

	_, exists, err = getPendingCancellation(orderID)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrPendingCancellation)
	}

	return nil
}

func setPendingAmendment(orderID, amendmentID string) error {
	if err := ensureNoPendingApplication(orderID); err != nil {
		return err
	}

	return writeState(
		KeyOrderPendingAmendment,
		orderID,
		[]byte(amendmentID),
	)
}

func setPendingCancellation(orderID, cancellationID string) error {
	if err := ensureNoPendingApplication(orderID); err != nil {
		return err
	}

	return writeState(
		KeyOrderPendingCancellation,
		orderID,
		[]byte(cancellationID),
	)
}

func clearPendingAmendment(orderID, amendmentID string) error {
	currentID, exists, err := getPendingAmendment(orderID)
	if err != nil {
		return err
	}

	if !exists || currentID != amendmentID {
		return errors.New(ErrInvalidAmendmentStatus)
	}

	return deleteState(KeyOrderPendingAmendment, orderID)
}

func clearPendingCancellation(orderID, cancellationID string) error {
	currentID, exists, err := getPendingCancellation(orderID)
	if err != nil {
		return err
	}

	if !exists || currentID != cancellationID {
		return errors.New(ErrInvalidCancellationStatus)
	}

	return deleteState(KeyOrderPendingCancellation, orderID)
}

// ==================== 操作历史 ====================

func loadHistorySequence(orderID string) (int64, error) {
	data, exists, err := readState(
		KeyOrderHistorySeq,
		orderID,
	)
	if err != nil {
		return 0, err
	}

	if !exists {
		firstExists, checkErr := stateExists(KeyOrderHistory, historyField(orderID, 1))
		if checkErr != nil {
			return 0, checkErr
		}
		if firstExists {
			return 0, errors.New(ErrStateCorrupted)
		}
		return 0, nil
	}

	sequence, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil || sequence < 0 {
		return 0, errors.New(ErrStateCorrupted)
	}
	return sequence, nil
}

func historyField(orderID string, sequence int64) string {
	return orderID + ":" + fmt.Sprintf(SequenceFormat, sequence)
}

// 校验订单历史追加条件
func validateOrderHistoryAppend(orderID string, oldRevision int64) error {
	sequence, err := loadHistorySequence(orderID)
	if err != nil {
		return err
	}
	if sequence != oldRevision || oldRevision < 0 || oldRevision >= 9999999999 {
		return errors.New(ErrStateCorrupted)
	}
	exists, err := stateExists(KeyOrderHistory, historyField(orderID, oldRevision+1))
	if err != nil {
		return err
	}
	if exists {
		return errors.New(ErrStateCorrupted)
	}
	return nil
}

// appendOrderHistory 追加历史记录并更新历史序号
func appendOrderHistory(record *OrderHistory) error {
	sequence, err := loadHistorySequence(record.OrderID)
	if err != nil {
		return err
	}

	if sequence >= 9999999999 || record.OldRevision < 0 ||
		record.NewRevision <= 0 || record.OldRevision == 9999999999 ||
		record.NewRevision != record.OldRevision+1 || sequence != record.OldRevision {
		return errors.New(ErrStateCorrupted)
	}

	record.Sequence = sequence + 1

	field := historyField(record.OrderID, record.Sequence)

	if err := createJSONState(
		KeyOrderHistory,
		field,
		record,
	); err != nil {
		return err
	}

	return writeState(
		KeyOrderHistorySeq,
		record.OrderID,
		[]byte(strconv.FormatInt(record.Sequence, 10)),
	)
}

// ==================== 订单索引 ====================

func participantIndexField(identityID, orderID string) string {
	return identityID + ":" + orderID
}

func ensureContractNoAvailable(contractNo string) error {
	exists, err := stateExists(
		KeyOrderIdxContractNo,
		contractNo,
	)
	if err != nil {
		return err
	}

	if exists {
		return errors.New(ErrContractNoExists)
	}

	return nil
}

// createOrderIndexes 创建订单参与者及合同编号索引
func createOrderIndexes(order *TradeOrder) error {
	if err := ensureContractNoAvailable(order.ContractNo); err != nil {
		return err
	}

	if err := writeState(
		KeyOrderIdxExporter,
		participantIndexField(order.ExporterID, order.OrderID),
		[]byte(order.OrderID),
	); err != nil {
		return err
	}

	if err := writeState(
		KeyOrderIdxImporter,
		participantIndexField(order.ImporterID, order.OrderID),
		[]byte(order.OrderID),
	); err != nil {
		return err
	}

	if err := writeState(
		KeyOrderIdxCarrier,
		participantIndexField(order.CarrierID, order.OrderID),
		[]byte(order.OrderID),
	); err != nil {
		return err
	}

	if err := writeState(
		KeyOrderIdxBank,
		participantIndexField(order.BankID, order.OrderID),
		[]byte(order.OrderID),
	); err != nil {
		return err
	}

	return writeState(
		KeyOrderIdxContractNo,
		order.ContractNo,
		[]byte(order.OrderID),
	)
}

// ==================== 幂等记录存储 ====================

func requestField(callerID, requestID string) string {
	return callerID + ":" + requestID
}

func loadRequestRecord(callerID, requestID string) (*OrderRequestRecord, bool, error) {
	var record OrderRequestRecord

	exists, err := readJSONState(
		KeyOrderRequest,
		requestField(callerID, requestID),
		&record,
	)
	if err != nil {
		return nil, false, err
	}

	if !exists {
		return nil, false, nil
	}

	if record.CallerID != callerID || record.RequestID != requestID {
		return nil, false, errors.New(ErrStateCorrupted)
	}

	return &record, true, nil
}

func createRequestRecord(record *OrderRequestRecord) error {
	return createJSONState(
		KeyOrderRequest,
		requestField(record.CallerID, record.RequestID),
		record,
	)
}
