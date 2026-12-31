package model

import (
	"math"
	"strconv"
)

// FormatBytes writes "48 KB", "0.3 MB", "1.2 GB": at most one decimal, and only
// below 10. The same in every language of the app.
func FormatBytes(bytes float64) string {
	units := []string{"KB", "MB", "GB", "TB"}
	value, unit := bytes/1000, 0
	for value >= 999.5 && unit < len(units)-1 { // which would be shown as 1000
		value, unit = value/1000, unit+1
	}
	if unit == 0 {
		if value > 0 {
			value = max(value, 1) // something is not nothing
		}
		return strconv.Itoa(int(math.RoundToEven(value))) + " KB"
	}
	if value < 9.95 {
		value = math.RoundToEven(value*10) / 10
	} else {
		value = math.RoundToEven(value)
	}
	return strconv.FormatFloat(value, 'f', -1, 64) + " " + units[unit]
}

func FormatSpeed(bytesPerSecond float64) string { return FormatBytes(bytesPerSecond) + "/s" }
