package main

import (
	"encoding/hex"
	"errors"

	"chainmaker.org/chainmaker/contract-sdk-go/v2/sdk"
	"chainmaker.org/chainmaker/protocol/v2"
)

// 链上物理状态键的最大长度
const maxPhysicalStateKeyLength = 600

func usesRawStateField(key string) bool {
	switch key {
	case KeyAuthIdentity, KeyAuthIdxIdentityID, KeySystemConfig:
		return true
	default:
		return false
	}
}

func validatePhysicalStateKey(key, field string) error {
	if err := protocol.CheckKeyFieldStr(key, field); err != nil {
		return err
	}
	if len(protocol.GetKeyStr(key, field)) > maxPhysicalStateKeyLength {
		return errors.New("physical state key too long")
	}
	return nil
}

func encodeStateField(key, field string) (string, error) {
	physical := field
	if !usesRawStateField(key) {
		if len(field) > maxPhysicalStateKeyLength/2 {
			return "", errors.New("logical state field too long")
		}
		physical = hex.EncodeToString([]byte(field))
	}
	if err := validatePhysicalStateKey(key, physical); err != nil {
		return "", err
	}
	return physical, nil
}

func decodeStateField(key, physical string) (string, error) {
	if err := validatePhysicalStateKey(key, physical); err != nil {
		return "", err
	}
	if usesRawStateField(key) {
		return physical, nil
	}
	raw, err := hex.DecodeString(physical)
	if err != nil || hex.EncodeToString(raw) != physical {
		return "", errors.New("noncanonical physical state field")
	}
	return string(raw), nil
}

// 读取身份模块原始链上状态
func getRawIdentityState(key, field string) ([]byte, error) {
	if !usesRawStateField(key) {
		return nil, errors.New("not a raw identity namespace")
	}
	if err := validatePhysicalStateKey(key, field); err != nil {
		return nil, err
	}
	return sdk.Instance.GetStateByte(key, field)
}

func putRawIdentityState(key, field string, value []byte) error {
	if !usesRawStateField(key) {
		return errors.New("not a raw identity namespace")
	}
	if err := validatePhysicalStateKey(key, field); err != nil {
		return err
	}
	return sdk.Instance.PutStateByte(key, field, value)
}

// 逻辑状态迭代器
type logicalIterator struct {
	inner             sdk.ResultSetKV
	key, start, limit string
	previous          string
	seen              bool
}

var errLogicalIteratorCorrupted = errors.New(ErrStateCorrupted)

func logicalIteratorReadError(err error) error {
	if errors.Is(err, errLogicalIteratorCorrupted) {
		return errors.New(ErrStateCorrupted)
	}
	return errors.New(ErrStateRead)
}

func newLogicalIterator(key, startField, limitField string) (*logicalIterator, error) {
	if startField >= limitField {
		return nil, errors.New("invalid logical iterator range")
	}
	start, err := encodeStateField(key, startField)
	if err != nil {
		return nil, err
	}
	limit, err := encodeStateField(key, limitField)
	if err != nil {
		return nil, err
	}
	inner, err := sdk.Instance.NewIteratorWithField(key, start, limit)
	if err != nil {
		return nil, err
	}
	if inner == nil {
		return nil, errors.New("nil state iterator")
	}
	return &logicalIterator{inner: inner, key: key, start: startField, limit: limitField}, nil
}

func (it *logicalIterator) HasNext() bool { return it.inner.HasNext() }

func (it *logicalIterator) Next() (string, string, []byte, error) {
	key, physical, value, err := it.inner.Next()
	if err != nil {
		return "", "", nil, err
	}
	if key != it.key {
		return "", "", nil, errLogicalIteratorCorrupted
	}
	field, err := decodeStateField(key, physical)
	if err != nil || field < it.start || field >= it.limit || (it.seen && field <= it.previous) {
		return "", "", nil, errLogicalIteratorCorrupted
	}
	it.previous, it.seen = field, true
	return key, field, value, nil
}

func (it *logicalIterator) Close() (bool, error) { return it.inner.Close() }
