package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
)

// ==================== 参数解析 ====================

const (
	MaxRequestSize       = 64 * 1024
	MaxTextLength        = 256
	MaxReasonLength      = 1024
	MaxDescriptionLength = 4096
)

var (
	idPattern = regexp.MustCompile(
		`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`,
	)

	currencyPattern = regexp.MustCompile(
		`^[A-Z]{3}$`,
	)

	pdfHashPattern = regexp.MustCompile(
		`^[a-f0-9]{64}$`,
	)
)

// decodeRequest 解析 SDK 的 data 参数
func decodeRequest(target interface{}) error {
	args := sdk.Instance.GetArgs()

	data, exists := args["data"]
	if !exists || len(data) == 0 {
		return errors.New(ErrInvalidArgument)
	}

	if len(data) > MaxRequestSize {
		return errors.New(ErrInvalidArgument)
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return errors.New(ErrJSONDecode)
	}

	if !utf8.Valid(data) {
		return errors.New(ErrInvalidArgument)
	}

	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return errors.New(ErrInvalidArgument)
	}

	decoder := json.NewDecoder(bytes.NewReader(data))

	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return errors.New(ErrJSONDecode)
	}

	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New(ErrJSONDecode)
	}

	return nil
}

// 拒绝包含重复字段的 JSON 请求
func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := consumeJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func consumeJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		keys := make([]string, 0)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("invalid JSON object key")
			}
			for _, previous := range keys {
				if strings.EqualFold(previous, key) {
					return errors.New("duplicate JSON object key")
				}
			}
			keys = append(keys, key)
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return errors.New("unterminated JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return errors.New("unterminated JSON array")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

// ==================== SHA256 哈希 ====================

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// hashJSON 对固定结构体序列化结果计算摘要
func hashJSON(value interface{}) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", errors.New(ErrJSONEncode)
	}

	return sha256Hex(data), nil
}

// ==================== 交易信息 ====================

type TransactionInfo struct {
	TxID      string
	Timestamp int64
}

func getTransactionInfo() (*TransactionInfo, error) {
	txID, err := sdk.Instance.GetTxId()
	if err != nil || txID == "" {
		return nil, errors.New(ErrTxID)
	}

	rawTimestamp, err := sdk.Instance.GetTxTimeStamp()
	if err != nil {
		return nil, errors.New(ErrTxTimestamp)
	}

	timestamp, err := strconv.ParseInt(rawTimestamp, 10, 64)
	if err != nil || timestamp <= 0 {
		return nil, errors.New(ErrTxTimestamp)
	}

	return &TransactionInfo{
		TxID:      txID,
		Timestamp: timestamp,
	}, nil
}

// ==================== 通用参数校验 ====================

func validateID(value string) error {
	if !idPattern.MatchString(value) {
		return errors.New(ErrInvalidArgument)
	}

	return nil
}

func validateText(value string, maxLength int, required bool) error {
	if !utf8.ValidString(value) {
		return errors.New(ErrInvalidArgument)
	}

	if required && strings.TrimSpace(value) == "" {
		return errors.New(ErrInvalidArgument)
	}

	if utf8.RuneCountInString(value) > maxLength {
		return errors.New(ErrInvalidArgument)
	}

	if strings.ContainsRune(value, '\x00') {
		return errors.New(ErrInvalidArgument)
	}

	return nil
}

func validateReason(reason string, required bool) error {
	return validateText(reason, MaxReasonLength, required)
}

func validateWriteRequest(req OrderWriteRequest) error {
	if err := validateID(req.RequestID); err != nil {
		return err
	}

	if err := validateID(req.OrderID); err != nil {
		return err
	}

	if req.ExpectedRevision < InitialOrderRevision {
		return errors.New(ErrInvalidArgument)
	}

	return nil
}

// ==================== PDF 信息校验 ====================

func validatePDFHash(hash string) error {
	if !pdfHashPattern.MatchString(hash) {
		return errors.New(ErrInvalidPDFHash)
	}

	return nil
}

func validatePDFInfo(hash, name, uri string) error {
	if err := validatePDFHash(hash); err != nil {
		return err
	}

	if err := validateText(name, MaxTextLength, true); err != nil {
		return err
	}

	if strings.ContainsAny(name, "/\\") ||
		!strings.EqualFold(path.Ext(name), ".pdf") {
		return errors.New(ErrInvalidArgument)
	}

	expectedURI := "contracts/" + hash + ".pdf"

	if uri != expectedURI {
		return errors.New(ErrInvalidArgument)
	}

	return nil
}

// ==================== 贸易业务参数 ====================

func validateCurrency(currency string) error {
	if !currencyPattern.MatchString(currency) {
		return errors.New(ErrInvalidCurrency)
	}

	return nil
}

func validateTradeTerm(term string) error {
	switch term {
	case "EXW", "FCA", "CPT", "CIP",
		"DAP", "DPU", "DDP",
		"FAS", "FOB", "CFR", "CIF":
		return nil

	default:
		return errors.New(ErrInvalidTradeTerm)
	}
}

// validateOrderBusinessData 校验完整合同业务数据
func validateOrderBusinessData(data OrderBusinessData) error {
	if err := validateText(
		data.GoodsName,
		MaxTextLength,
		true,
	); err != nil {
		return err
	}

	if err := validateText(
		data.GoodsDesc,
		MaxDescriptionLength,
		false,
	); err != nil {
		return err
	}

	if data.Quantity <= 0 {
		return errors.New(ErrInvalidQuantity)
	}

	if err := validateText(
		data.QuantityUnit,
		32,
		true,
	); err != nil {
		return err
	}

	if data.Amount <= 0 {
		return errors.New(ErrInvalidAmount)
	}

	if err := validateCurrency(data.Currency); err != nil {
		return err
	}

	if err := validateText(
		data.DeparturePort,
		MaxTextLength,
		true,
	); err != nil {
		return err
	}

	if err := validateText(
		data.DestinationPort,
		MaxTextLength,
		true,
	); err != nil {
		return err
	}

	if err := validateTradeTerm(data.TradeTerm); err != nil {
		return err
	}

	return validatePDFInfo(
		data.PDFHash,
		data.PDFName,
		data.PDFURI,
	)
}

// ==================== 创建订单参数校验 ====================

func validateCreateOrderRequest(req CreateTradeOrderRequest) error {
	ids := []string{
		req.RequestID,
		req.OrderID,
		req.ContractNo,
		req.ImporterID,
		req.CarrierID,
		req.BankID,
	}

	for _, id := range ids {
		if err := validateID(id); err != nil {
			return err
		}
	}

	return validateOrderBusinessData(req.OrderBusinessData)
}

// ==================== 并发控制 ====================

func checkRevision(order *TradeOrder, expected int64) error {
	if order.Revision != expected {
		return errors.New(ErrRevisionConflict)
	}

	return nil
}

func checkVersion(order *TradeOrder, expected int64) error {
	if order.Version != expected {
		return errors.New(ErrVersionConflict)
	}

	return nil
}

// ==================== 状态校验 ====================

func requireOrderStatus(order *TradeOrder, allowed ...string) error {
	for _, status := range allowed {
		if order.Status == status {
			return nil
		}
	}

	return errors.New(ErrInvalidOrderStatus)
}

// ensureOrderUnlocked 检查是否进入后续贸易业务
func ensureOrderUnlocked(order *TradeOrder) error {
	if order.LCOpened || order.BLIssued {
		return errors.New(ErrOrderLocked)
	}

	return nil
}

// ==================== 正式版本快照 ====================

func buildOrderSnapshot(order *TradeOrder) OrderVersionSnapshot {
	return OrderVersionSnapshot{
		OrderID:           order.OrderID,
		ContractNo:        order.ContractNo,
		ExporterID:        order.ExporterID,
		ImporterID:        order.ImporterID,
		CarrierID:         order.CarrierID,
		BankID:            order.BankID,
		OrderBusinessData: order.OrderBusinessData,
	}
}

// ==================== 正式版本完整性校验 ====================

// validateStoredOrderVersion 校验指定订单当前正式版本自身的完整性。
//
// 校验内容：
// 1. 订单对象不能为空。
// 2. 订单必须具有有效的正式版本号。
// 3. 对应正式版本记录必须存在。
// 4. 正式版本快照的哈希值必须正确。
//
// 本函数不要求当前订单业务数据与正式版本快照一致，
// 因此可以用于被拒绝后重新编辑的草稿订单。
//
// 本函数只读取链上状态，不执行任何写入。
func validateStoredOrderVersion(order *TradeOrder) (*OrderVersion, error) {
	if order == nil {
		return nil, errors.New(ErrInvalidArgument)
	}

	// 正式订单必须至少具有一个正式版本。
	if order.Version <= InitialOrderVersion {
		return nil, errors.New(ErrVersionConflict)
	}

	record, err := loadOrderVersion(
		order.OrderID,
		order.Version,
	)
	if err != nil {
		return nil, err
	}

	recordHash, err := hashJSON(record.OrderData)
	if err != nil {
		return nil, err
	}

	if recordHash != record.OrderDataHash {
		return nil, errors.New(ErrStateCorrupted)
	}

	return record, nil
}

// validateOrderVersionIdentity 校验订单不可变身份字段。
//
// 再次提交时，允许修改合同业务数据，
// 但不允许修改订单标识、合同编号及参与方身份。
func validateOrderVersionIdentity(
	order *TradeOrder,
	snapshot OrderVersionSnapshot,
) error {
	if order == nil {
		return errors.New(ErrInvalidArgument)
	}

	if order.OrderID != snapshot.OrderID ||
		order.ContractNo != snapshot.ContractNo ||
		order.ExporterID != snapshot.ExporterID ||
		order.ImporterID != snapshot.ImporterID ||
		order.CarrierID != snapshot.CarrierID ||
		order.BankID != snapshot.BankID {
		return errors.New(ErrStateCorrupted)
	}

	return nil
}

// validateCurrentOrderVersion 校验当前订单与正式合同版本的一致性。
//
// 校验内容：
// 1. 当前正式合同版本自身必须完整。
// 2. 当前订单业务快照必须与正式合同版本一致。
//
// 本函数适用于发送确认、确认订单、拒绝订单等
// 不允许修改正式合同业务数据的操作。
//
// 本函数只读取链上状态，不执行任何写入。
func validateCurrentOrderVersion(order *TradeOrder) error {
	record, err := validateStoredOrderVersion(order)
	if err != nil {
		return err
	}

	currentSnapshot := buildOrderSnapshot(order)

	currentHash, err := hashJSON(currentSnapshot)
	if err != nil {
		return err
	}

	if currentHash != record.OrderDataHash {
		return errors.New(ErrStateCorrupted)
	}

	return nil
}
