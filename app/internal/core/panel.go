package core

import "strings"

// The panel is the part of Vowtro that a customer shows inside their own platform (VTO-02.14). Their server says who
// is signed in there. What that person may do is decided here, from their role in Vowtro. The server side of it is
// part of the commercial edition.

const panelPrefix = "vtp_"

func IsPanelToken(secret string) bool { return strings.HasPrefix(secret, panelPrefix) }

// PanelSession is someone using the panel.
type PanelSession struct {
	// Platform is the name of the API key that let them in.
	Platform string `json:"platform" db:"platform"`
	// OwnRole is their role in Vowtro. Until they confirm, they can only look.
	OwnRole   string `json:"own_role" db:"own_role"`
	Confirmed bool   `json:"confirmed" db:"confirmed"`
	// AboutPerson means that this panel only shows one customer of theirs, and nothing else.
	AboutPerson bool   `json:"about_person" db:"about_person"`
	PersonEnc   []byte `json:"-" db:"person_enc"`
}
