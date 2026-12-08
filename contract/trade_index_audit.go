package main

import (
	"encoding/json"
	"errors"
	"strings"
)

// 查询指定业务对象的索引范围
func readTradeIndexRange(indexKey, prefix, end string) ([]string, error) {
	it, err := newLogicalIterator(indexKey, prefix, end)
	if err != nil {
		return nil, errors.New(ErrStateRead)
	}
	values := make([]string, 0)
	var resultErr error
	for it.HasNext() {
		key, field, raw, nextErr := it.Next()
		if nextErr != nil {
			resultErr = logicalIteratorReadError(nextErr)
			break
		}
		var value string
		if key != indexKey || !strings.HasPrefix(field, prefix) || json.Unmarshal(raw, &value) != nil || value == "" || strings.TrimPrefix(field, prefix) != value {
			resultErr = tradeCorrupted()
			break
		}
		values = append(values, value)
	}
	closed, closeErr := it.Close()
	if resultErr != nil {
		return nil, resultErr
	}
	if closeErr != nil || !closed {
		return nil, errors.New(ErrStateRead)
	}
	return values, nil
}
