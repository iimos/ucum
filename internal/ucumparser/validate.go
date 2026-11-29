package ucumparser

import (
	"errors"
	"github.com/iimos/ucum/internal/data"
	"github.com/iimos/ucum/internal/types"
)

func validate(u types.Unit) error {
	// special units cannot take part in any algebraic operations involving other units
	// https://ucum.org/ucum#section-Special-Units-on-non-ratio-Scales
	//
	// A bare annotation is the unity (UCUM §6■4), so it does not count as
	// another unit here: "{x}.Cel" is the same term as "1.Cel", which is the
	// scaled special unit that §22■5 allows.
	units := 0
	for comp := range u.Components {
		if comp.AtomCode != "" {
			units++
		}
	}
	for comp, exponent := range u.Components {
		if _, isSpecial := data.SpecialUnits[comp.AtomCode]; isSpecial {
			if units > 1 {
				return errors.New("ucum: invalid unit: non-ratio unit '" + comp.AtomCode + "' cannot be combined with other units")
			}
			if exponent != 1 {
				return errors.New("ucum: invalid unit: non-ratio unit '" + comp.AtomCode + "' cannot be raised to a power")
			}
		}
	}
	return nil
}
