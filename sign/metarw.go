package sign

import (
	"errors"
	"slices"
)

var ErrNotFound error = errors.New("key not found")
var ErrOutOfRange error = errors.New("OutOfRange")

// MetaRW 按"字段名 -> 段下标"读写一段 | 分隔的明文。
// 注意：data 的长度以真实抓包为准，dataStruct 只是已知字段名，
// 两者长度可能不一致（App 版本升级会加段），因此所有访问都必须做越界判断。
type MetaRW struct {
	data       []string
	dataStruct []string
}

func (rw *MetaRW) Sget(key string) string {
	get, err := rw.Get(key)
	if err != nil {
		return ""
	}
	return get
}

func (rw *MetaRW) Get(key string) (string, error) {
	index := slices.Index(rw.dataStruct, key)
	if index < 0 {
		return "", ErrNotFound
	}
	if index >= len(rw.data) {
		return "", ErrOutOfRange
	}
	return rw.data[index], nil
}

func (rw *MetaRW) Modify(key, val string) error {
	index := slices.Index(rw.dataStruct, key)
	if index < 0 {
		return ErrNotFound
	}
	if index >= len(rw.data) {
		return ErrOutOfRange
	}
	rw.data[index] = val
	return nil
}

// Len 返回实际段数。
func (rw *MetaRW) Len() int { return len(rw.data) }

// Snames 返回已知字段名（用于打印）。
func (rw *MetaRW) Snames() []string { return rw.dataStruct }
