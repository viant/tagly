package choice

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/francoispqt/gojay"
)

func (e *Enum) inputOrdinal(number json.Number) (json.Number, error) {
	switch e.numberPolicy {
	case "gojayInt":
		return gojayOrdinal(number)
	case "intOrFloat64":
		text := number.String()
		if strings.ContainsAny(text, ".eE") {
			value, err := strconv.ParseFloat(text, 64)
			if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
				return "", fmt.Errorf("numeric enum input is outside the finite float64 range")
			}
			return json.Number(strconv.FormatFloat(value, 'f', -1, 64)), nil
		}
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return "", fmt.Errorf("numeric enum input is outside the int64 range")
		}
		return json.Number(strconv.FormatInt(id, 10)), nil
	default:
		return ordinal(number.String())
	}
}

// DecodeJSON has already validated a single JSON number and retained its spelling.
func gojayOrdinal(number json.Number) (ordinal json.Number, err error) {
	defer func() {
		if recover() != nil {
			ordinal, err = "", fmt.Errorf("invalid numeric enum input")
		}
	}()
	var id int
	if err := gojay.Unsafe.Unmarshal([]byte(number), &id); err != nil {
		return "", fmt.Errorf("invalid numeric enum input: %w", err)
	}
	return json.Number(strconv.Itoa(id)), nil
}
