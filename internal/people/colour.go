package people

import (
	"errors"
	"strings"

	"github.com/zweiundeins/lith/writer"
)

// Colour is a colour a person picks for their face, caret and name tag
// (FR-121). The names are the document palette's (tokens.css,
// --tk-hue-<name>); faces take one of sixteen hues (data-hue), so each
// name stands for the face hue nearest its own.
type Colour struct {
	Name string // as the menu shows it
	Hue  int    // 0 to 15, as Person.Hue
}

// Colours are the palette, in hue order.
var Colours = []Colour{
	{"Red", 1},     // --tk-hue-red 25
	{"Orange", 2},  // 55
	{"Yellow", 4},  // 85
	{"Green", 7},   // 150
	{"Teal", 9},    // 195
	{"Blue", 11},   // 250
	{"Purple", 13}, // 300
}

// ColourOf is the palette's colour of a hue, if it has one.
func ColourOf(hue int) (Colour, bool) {
	for _, c := range Colours {
		if c.Hue == hue {
			return c, true
		}
	}
	return Colour{}, false
}

// SetColour changes a person's colour to one of the palette's, named
// without regard to case (FR-121).
type SetColour struct {
	Person string
	Colour string
}

func (c SetColour) Validate() error {
	if !ValidID(c.Person) {
		return errors.New("colour: no such person")
	}
	return nil
}

func (c SetColour) Apply(tx *writer.Tx) error {
	hue := -1
	for _, k := range Colours {
		if strings.EqualFold(k.Name, c.Colour) {
			hue = k.Hue
		}
	}
	if hue < 0 {
		return &fieldRefusal{field: "colour", Refusal: writer.Refusal{Msg: "Pick one of the colours."}}
	}
	res, err := tx.Exec(`UPDATE people SET hue = ? WHERE id = ? AND kind IN ('guest', 'account') AND hue != ?`, hue, c.Person, hue)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	tx.Touch(Topic, PersonTopic(c.Person))
	return nil
}
