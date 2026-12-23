package props

import (
	"time"

	"github.com/a-h/templ"
)

// RelativeTime defines the props for the RelativeTime component.
type RelativeTime struct {
	ID         string
	Class      string
	Attributes templ.Attributes
	// Time is the moment shown, as "now", "5 minutes ago", "yesterday" or,
	// a week or more away, its date.
	Time time.Time
}
