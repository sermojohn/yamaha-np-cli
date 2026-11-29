package rn301

import (
	"math"
	"strconv"
	"strings"
)

// numVal is the receiver's fixed-point number: Val × 10^-Exp, plus a unit.
type numVal struct {
	Val  string `xml:"Val"`
	Exp  string `xml:"Exp"`
	Unit string `xml:"Unit"`
}

// value returns the number and whether Val was numeric (a running seek
// reports "Auto Up" instead).
func (n numVal) value() (float64, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(n.Val))
	if err != nil {
		return 0, false
	}
	exp, _ := strconv.Atoi(strings.TrimSpace(n.Exp))
	return fixedPoint(v, exp), true
}

// fixedPoint converts Val/Exp, e.g. (10280, 2) → 102.8.
func fixedPoint(val, exp int) float64 {
	f := float64(val) / math.Pow10(exp)
	// round away binary noise at the given precision
	p := math.Pow10(exp)
	return math.Round(f*p) / p
}

func onOff(s string) bool        { return strings.EqualFold(strings.TrimSpace(s), "On") }
func assertNegate(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "Assert") }
func readyState(s string) bool   { return strings.EqualFold(strings.TrimSpace(s), "Ready") }

func itoa(i int) string { return strconv.Itoa(i) }

func onOffStr(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// escape escapes text for use inside an XML element or attribute.
func escape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
