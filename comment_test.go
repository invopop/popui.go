package popui

import (
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/invopop/popui.go/props"
)

// hxGet is the htmx attribute the tests put on links.
const hxGet = "hx-get"

// justNow is the text for a time within a minute of now.
const justNow = "now"

// relativeTimeCases are shared with tests/relative_time.test.cjs, which
// checks popui.formatRelativeTime gives the same English text.
var relativeTimeCases = []struct {
	ago  time.Duration
	want string
}{
	{0, justNow},
	{59 * time.Second, justNow},
	{-30 * time.Second, justNow},
	{time.Minute, "1 minute ago"},
	{5*time.Minute + 30*time.Second, "5 minutes ago"},
	{time.Hour, "1 hour ago"},
	{23 * time.Hour, "23 hours ago"},
	{24 * time.Hour, "yesterday"},
	{47 * time.Hour, "yesterday"},
	{48 * time.Hour, "2 days ago"},
	{-3 * time.Hour, "in 3 hours"},
	{-30 * time.Hour, "tomorrow"},
}

func TestRelativeTimeText(t *testing.T) {
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	for _, c := range relativeTimeCases {
		if got := relativeTimeText(now.Add(-c.ago), now); got != c.want {
			t.Errorf("%v ago: got %q, want %q", c.ago, got, c.want)
		}
	}
	if got := relativeTimeText(time.Date(2026, 5, 9, 9, 0, 0, 0, time.UTC), now); got != "May 9" {
		t.Errorf("this year: got %q", got)
	}
	if got := relativeTimeText(time.Date(2025, 3, 16, 9, 0, 0, 0, time.UTC), now); got != "Mar 16, 2025" {
		t.Errorf("last year: got %q", got)
	}
}

func TestRelativeTimeMarkup(t *testing.T) {
	at := time.Date(2025, 3, 16, 14, 2, 0, 0, time.UTC)
	html := renderWith(t, RelativeTime(props.RelativeTime{Time: at}), nil)
	for _, want := range []string{"data-relative-time", `datetime="2025-03-16T14:02:00Z"`, `title="Mar 16, 2025, 2:02 PM"`, ">Mar 16, 2025</time>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
}

// TestComment checks a clickable comment stretches its link over itself,
// clamps its body and counts its replies.
func TestComment(t *testing.T) {
	html := renderWith(t, Comment(props.Comment{
		Author:  "Marc Dubois",
		Time:    time.Now().Add(-time.Hour),
		Clamp:   2,
		Replies: 2,
		Href:    "/comments/1",
	}), templ.Raw("Payment in two instalments"))
	for _, want := range []string{
		`<a href="/comments/1"`, "after:inset-0", ">Marc Dubois</a>", ">MD</div>",
		"1 hour ago", "line-clamp-2", "Payment in two instalments", ">2 replies</p>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
}

// TestCommentButton checks link attributes without an address make the
// comment a button, and an agent without an avatar shows the bot icon.
func TestCommentButton(t *testing.T) {
	html := renderWith(t, Comment(props.Comment{
		Author:         "Agent",
		Agent:          true,
		Replies:        1,
		LinkAttributes: templ.Attributes{hxGet: "/comments/2"},
	}), nil)
	for _, want := range []string{"data-agent", `<button type="button"`, `hx-get="/comments/2"`, "<svg", ">1 reply</p>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
}

// TestCommentPlain checks a comment with nowhere to go has no link, and
// shows the whole body.
func TestCommentPlain(t *testing.T) {
	html := renderWith(t, Comment(props.Comment{Author: "Laura Pérez", Resolved: true}), nil)
	if strings.Contains(html, "<a ") || strings.Contains(html, "<button") || strings.Contains(html, "line-clamp") {
		t.Errorf("plain comment is clickable or clamped:\n%s", html)
	}
	for _, want := range []string{"data-resolved", ">LP</div>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
}

func TestCommentsResolved(t *testing.T) {
	html := renderWith(t, CommentsResolved(props.CommentsResolved{Count: 3}), nil)
	for _, want := range []string{"<details", ">3 resolved</span>", ">Hide resolved</span>"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
	if strings.Contains(html, " open") {
		t.Errorf("closed by default:\n%s", html)
	}
}

func TestInitials(t *testing.T) {
	for name, want := range map[string]string{"Marc Dubois": "MD", "juan de la Cruz": "JC", "Agent": "A", "": "", "Jean-Luc": "JL"} {
		if got := initials(name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

func TestCommentAvatarImage(t *testing.T) {
	html := renderWith(t, Comment(props.Comment{
		Author:      "Sam Lown",
		Avatar:      props.Avatar{Initial: "SL"},
		AvatarImage: "/sam.png",
	}), nil)
	if !strings.Contains(html, `src="/sam.png"`) || !strings.Contains(html, `alt=""`) {
		t.Errorf("want the picture, marked decorative, in:\n%s", html)
	}
	if strings.Contains(html, ">SL<") || strings.Contains(html, "//") {
		t.Errorf("want neither initials nor template comments in:\n%s", html)
	}
}

func TestCommentsResolvedGroup(t *testing.T) {
	html := renderWith(t, CommentsResolved(props.CommentsResolved{Count: 1}), nil)
	// A named group, so an open Accordion around it doesn't switch the label.
	for _, want := range []string{"group/resolved", "group-open/resolved:hidden", "group-open/resolved:inline"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in:\n%s", want, html)
		}
	}
}

func TestCommentBodyActions(t *testing.T) {
	html := renderWith(t, Comment(props.Comment{Author: "Sam Lown", Href: "/comments/1"}), nil)
	// Body links and buttons stay above the link stretched over the comment.
	if !strings.Contains(html, "[&amp;_a]:relative [&amp;_button]:relative") {
		t.Errorf("body actions not raised in:\n%s", html)
	}
}
