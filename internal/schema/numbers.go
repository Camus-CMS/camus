package schema

import (
	"fmt"
	"math"
)

// The numbers of a page: a field "number", typed, and a field "range", chosen on a slider between a smallest and a
// largest value (FieldDef.Min and Max; 0 and 100 where a range names none). Both go in steps of FieldDef.Step where
// it names one, a range in steps of 1 without one, as the slider of a browser does; the steps count from the smallest
// value (from 0 without one).

// The bounds of a range that names none, as the slider of a browser has them.
const (
	rangeLeast = 0.0
	rangeMost  = 100.0
)

// numberKinds are the kinds of field that hold a number, with bounds and a step.
var numberKinds = map[string]bool{"number": true, "range": true}

// Bounds are the smallest and the largest value of a field "number" or "range", each nil where there is none: a range
// has 0 and 100 where it names none.
func (f FieldDef) Bounds() (least, most *float64) {
	least, most = f.Min, f.Max
	if f.Type == "range" {
		if least == nil {
			least = new(rangeLeast)
		}
		if most == nil {
			most = new(rangeMost)
		}
	}
	return least, most
}

// numberProblems checks how a field writes its numbers: a step only for a number or a range, and more than 0; the
// smallest value not more than the largest, and below it for a range, whose slider has room between them.
func numberProblems(where string, field FieldDef) []string {
	var out []string
	if field.Step != nil && !numberKinds[field.Type] {
		out = append(out, where+": only a field of type number or range has a step")
	} else if field.Step != nil && !(*field.Step > 0) {
		out = append(out, where+": step must be more than 0")
	}
	if !numberKinds[field.Type] {
		return out
	}
	least, most := field.Bounds()
	switch {
	case least == nil || most == nil:
	case *least > *most:
		out = append(out, where+": min is more than max")
	case field.Type == "range" && *least == *most:
		out = append(out, where+": a range needs a min below its max")
	}
	return out
}

// checkNumber checks a value of a field "number" or "range": a number between its bounds, on one of its steps.
func checkNumber(field FieldDef, value any) error {
	number, ok := numberOf(value)
	least, most := field.Bounds()
	switch {
	case !ok:
		return fmt.Errorf("must be a number")
	case least != nil && number < *least:
		return fmt.Errorf("must be at least %g", *least)
	case most != nil && number > *most:
		return fmt.Errorf("must be at most %g", *most)
	}
	if step := field.StepOf(); step != nil && *step > 0 && !onStep(number, least, *step) {
		from := 0.0
		if least != nil {
			from = *least
		}
		return fmt.Errorf("must be in steps of %g from %g", *step, from)
	}
	return nil
}

// StepOf is the step of a field "number" or "range": its own, else 1 for a range; nil for none.
func (f FieldDef) StepOf() *float64 {
	if f.Step == nil && f.Type == "range" {
		return new(1.0)
	}
	return f.Step
}

// onStep says whether a number lies on a step from the smallest value (from 0 without one), within what the
// arithmetic of a computer leaves of a decimal step (0.1 is no exact binary number).
func onStep(number float64, least *float64, step float64) bool {
	from := 0.0
	if least != nil {
		from = *least
	}
	steps := (number - from) / step
	return math.Abs(steps-math.Round(steps)) < 1e-9
}

// Fraction is where the value of a field "range" lies between its bounds, from 0 (its smallest value) to 1 (its
// largest); ok is false for another kind, or a value that is no number.
func (f FieldDef) Fraction(value any) (fraction float64, ok bool) {
	number, isNumber := numberOf(value)
	least, most := f.Bounds()
	if f.Type != "range" || !isNumber || least == nil || most == nil || *most <= *least {
		return 0, false
	}
	return math.Min(math.Max((number-*least)/(*most-*least), 0), 1), true
}
