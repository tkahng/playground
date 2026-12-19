package utils

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func MarshalJSONByte[T any](v T) []byte {
	jsonData, _ := json.Marshal(v)
	return jsonData
}

// func MarshalJSON[T any](v T) string {
// 	jsonData, _ := json.MarshalIndent(v, "", "  ")
// 	return string(jsonData)
// }

func UnmarshalJSON[T any](r []byte) (T, error) {
	var v T
	if err := json.Unmarshal(r, &v); err != nil {
		return v, fmt.Errorf("decode json: %w", err)
	}
	return v, nil
}

func PrettyPrintJSON[T any](v T) {
	jsonData, _ := json.MarshalIndent(v, "", "  ")
	println(string(jsonData))
}

func ParseValidUUIDs(ids ...string) []uuid.UUID {
	uuids := []uuid.UUID{}
	for _, id := range ids {
		parsed, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		uuids = append(uuids, parsed)
	}
	return uuids
}

func Int64ToISODate(timestamp int64) time.Time {
	return time.Unix(timestamp, 0)
}

// Int64ToOptionalISODate returns nil for 0, which Stripe uses for unset timestamps.
func Int64ToOptionalISODate(timestamp int64) *time.Time {
	if timestamp == 0 {
		return nil
	}
	date := Int64ToISODate(timestamp)
	return &date
}

func WithPrefix(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return fmt.Sprintf("%s.%s", prefix, name)
}

func Quote(name string) string {
	return fmt.Sprintf("\"%s\"", name)
}
