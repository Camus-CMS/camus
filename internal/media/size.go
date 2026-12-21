package media

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// sizeUnits are the units a size may be written in: decimal (KB = 1000 bytes) and binary (KiB = 1024 bytes).
var sizeUnits = map[string]float64{
	"": 1, "b": 1,
	"kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12,
	"kib": 1 << 10, "mib": 1 << 20, "gib": 1 << 30, "tib": 1 << 40,
}

// ParseSize reads a size such as "500MB", "5GB", "1.5 GiB" or "1048576" (bytes) into bytes. "" is 0 (no limit).
func ParseSize(text string) (int64, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return 0, nil
	}
	end := strings.IndexFunc(text, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if end < 0 {
		end = len(text)
	}
	number, err := strconv.ParseFloat(text[:end], 64)
	unit, known := sizeUnits[strings.TrimSpace(text[end:])]
	if err != nil || !known || number < 0 || number*unit > math.MaxInt64 {
		return 0, fmt.Errorf("invalid size %q (e.g. 500MB, 5GB, 2GiB)", text)
	}
	return int64(number * unit), nil
}

// FormatSize writes a size in bytes for people: "512 B", "1.2 MB", "5.0 GB" (decimal units).
func FormatSize(size int64) string {
	switch {
	case size < 1000:
		return strconv.FormatInt(size, 10) + " B"
	case size < 1e6:
		return fmt.Sprintf("%.1f KB", float64(size)/1e3)
	case size < 1e9:
		return fmt.Sprintf("%.1f MB", float64(size)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(size)/1e9)
}
