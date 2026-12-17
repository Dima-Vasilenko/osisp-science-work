package storage

import (
	"encoding/json"
	"strconv"
)

var (
	jsonMarshal   = json.Marshal
	jsonUnmarshal = json.Unmarshal
)

func trimFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
