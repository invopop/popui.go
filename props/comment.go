package props

import (
	"time"

	"github.com/a-h/templ"
)

// Comments defines the props for the Comments component.
type Comments struct {
	ID         string
	Class      string
	Attributes templ.Attributes
	// Title heads the list, such as "Comments". Empty shows no heading, as
	// in a thread.
	Title string
}

// Comment defines the props for the Comment component.
type Comment struct {
	ID         string
	Class      string
	Attributes templ.Attributes
	// Author is the name of whoever wrote the comment.
	Author string
	// Avatar holds the author's initials and their color, when there's no
	// AvatarImage.
	Avatar Avatar
	// AvatarImage is the address of the author's picture.
	AvatarImage string `jsonschema:"format=uri-reference"`
	// Agent marks a comment an agent wrote, not a person. Without an avatar
	// of its own, it shows the bot icon.
	Agent bool
	// Time is when the comment was written, shown relative to now and kept
	// current, as RelativeTime does.
	Time time.Time
	// Clamp cuts the body off after this many lines, from 1 to 6, as in a
	// list of comments. Zero shows all of it, as in the comment's thread.
	Clamp int
	// Replies is the number of replies, shown below the body when there
	// are any.
	Replies int
	// RepliesLabel replaces "1 reply" or "N replies", as in another
	// language.
	RepliesLabel string
	// Resolved shows the comment muted, as one already dealt with.
	Resolved bool
	// Href makes the whole comment a link, such as to its thread.
	Href templ.SafeURL
	// LinkAttributes are added to the element that makes the comment
	// clickable, such as hx-get to load its thread or @click to open a side
	// panel. With them and no Href, the comment is a button.
	LinkAttributes templ.Attributes
	// Selected highlights the comment whose thread is open.
	Selected bool
}

// CommentReplies defines the props for the CommentReplies component.
type CommentReplies struct {
	ID         string
	Class      string
	Attributes templ.Attributes
	// Count is the number of replies, shown on the line above them.
	Count int
	// Label replaces "1 reply" or "N replies", as in another language.
	Label string
}

// CommentsResolved defines the props for the CommentsResolved component.
type CommentsResolved struct {
	ID         string
	Class      string
	Attributes templ.Attributes
	// Count is the number of resolved comments, shown on the button that
	// shows them.
	Count int
	// Label replaces "N resolved", the button that shows them.
	Label string
	// HideLabel replaces "Hide resolved", the button that hides them again.
	HideLabel string
	// Open shows the resolved comments from the start.
	Open bool
}
