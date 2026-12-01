// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitor

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/domain"
)

var decimal = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

// Parse decodes a complete SPEC 2.9 configuration. Keeping raw JSON values
// here preserves integer IDs beyond the precision of a float64.
func Parse(kind domain.MonitorKind, data []byte) (domain.Monitor, error) {
	var in struct {
		Alive, Minutes, Num, Index, Val1, Val2, Notify, Active, Notified json.RawMessage
		Field, Calc, Eval                                                string
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return domain.Monitor{}, err
	}
	m := domain.Monitor{Kind: kind}
	var err error
	if m.Active, err = boolean(in.Active); err != nil {
		return domain.Monitor{}, fmt.Errorf("active: %w", err)
	}
	if m.Notified, err = boolean(in.Notified); err != nil {
		return domain.Monitor{}, fmt.Errorf("notified: %w", err)
	}
	if len(in.Notify) > 0 && string(in.Notify) != "null" && string(in.Notify) != `""` {
		s := scalar(in.Notify)
		if in.Notify[0] == '"' && strings.Trim(s, "0123456789") != "" {
			return domain.Monitor{}, errors.New("notify must be a digit string")
		}
		m.NotifyID, err = integer(s, 1, math.MaxInt64)
		if err != nil {
			return domain.Monitor{}, fmt.Errorf("notify: %w", err)
		}
	}
	switch kind {
	case domain.MonitorAlive:
		if len(in.Alive) != 0 && len(in.Minutes) != 0 {
			return domain.Monitor{}, errors.New("specify alive or minutes once")
		}
		if len(in.Alive) == 0 {
			in.Alive = in.Minutes
		}
		n, err := integer(scalar(in.Alive), 1, 10080)
		if err != nil {
			return domain.Monitor{}, fmt.Errorf("alive: %w", err)
		}
		m.AliveMinutes = int(n)
	case domain.MonitorData:
		if len(in.Index) > 0 {
			pos, err := integer(scalar(in.Index), 0, math.MaxInt)
			if err != nil {
				return domain.Monitor{}, fmt.Errorf("index: %w", err)
			}
			m.Pos = int(pos)
		}
		n, err := integer(scalar(in.Num), 1, 10)
		if err != nil {
			return domain.Monitor{}, fmt.Errorf("num: %w", err)
		}
		r := domain.DataRule{Field: in.Field, Num: int(n), Calc: in.Calc, Eval: in.Eval}
		if r.Calc == "average" {
			r.Calc = "avg"
		}
		if r.Val1, err = number(scalar(in.Val1)); err != nil {
			return domain.Monitor{}, fmt.Errorf("val1: %w", err)
		}
		if s := strings.TrimSpace(scalar(in.Val2)); s != "" || r.Eval == "in" || r.Eval == "out" {
			if r.Val2, err = number(s); err != nil {
				return domain.Monitor{}, fmt.Errorf("val2: %w", err)
			}
		}
		if r.Eval != "in" && r.Eval != "out" {
			r.Val2 = 0
		}
		if err := ValidateRule(r); err != nil {
			return domain.Monitor{}, err
		}
		m.Rule = r
	default:
		return domain.Monitor{}, errors.New("unknown monitor kind")
	}
	return m, nil
}

func scalar(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '"' {
		return string(raw)
	}
	var s string
	_ = json.Unmarshal(raw, &s) // The enclosing object was already decoded.
	return s
}

func boolean(raw json.RawMessage) (bool, error) {
	if len(raw) == 0 {
		return false, nil
	}
	switch scalar(raw) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, errors.New("expected true or false")
}

func number(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if decimal.MatchString(s) {
		if n, err := strconv.ParseFloat(s, 64); err == nil && !math.IsInf(n, 0) {
			return n, nil
		}
	}
	return 0, errors.New("expected a finite decimal number")
}

func integer(s string, low, high int64) (int64, error) {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n >= low && n <= high {
			return n, nil
		}
	} else if decimal.MatchString(s) {
		// Allow integral exponent and fraction forms without rounding IDs,
		// or rounding a nearly integral decimal across a range boundary.
		r, ok := new(big.Rat).SetString(s)
		if ok && r.IsInt() && r.Num().IsInt64() {
			n := r.Num().Int64()
			if n >= low && n <= high {
				return n, nil
			}
		}
	}
	return 0, fmt.Errorf("expected an integer in [%d, %d]", low, high)
}

// ValidateRule also checks typed rules restored directly from the store.
func ValidateRule(r domain.DataRule) error {
	if len(r.Field) != 2 || r.Field[0] != 'd' || r.Field[1] < '1' || r.Field[1] > '8' {
		return errors.New("field must be d1 through d8")
	}
	if r.Num < 1 || r.Num > 10 {
		return errors.New("num must be 1 through 10")
	}
	switch r.Calc {
	case "avg", "min", "max", "sum":
	default:
		return errors.New("unknown aggregate")
	}
	if math.IsNaN(r.Val1) || math.IsInf(r.Val1, 0) || math.IsNaN(r.Val2) || math.IsInf(r.Val2, 0) {
		return errors.New("threshold must be finite")
	}
	switch r.Eval {
	case "lt", "le", "gt", "ge", "eq", "ne":
	case "in", "out":
		if r.Val1 >= r.Val2 {
			return errors.New("range requires val1 < val2")
		}
	default:
		return errors.New("unknown comparison")
	}
	return nil
}
