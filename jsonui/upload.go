package jsonui

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/a-h/templ"
	"github.com/invopop/popui.go/alpine"
	"github.com/invopop/popui.go/props"
)

const uploadFileType = "upload_file"

// UploadFile is the props of the "upload_file" node, a file picker row with
// a preview image and Upload/Remove buttons. The node's "model" is the data
// path holding the file URL, and its "on" handlers take "select" and
// "remove" actions, e.g.
//
//	{
//	  "is": "upload_file",
//	  "model": "config.logo_url",
//	  "props": {"loading": "ui.uploading"},
//	  "on": {
//	    "select": {"action": "asset.choose", "accept": "image/*", "into": "config.logo_url", "busy": "ui.uploading"},
//	    "remove": {"action": "set", "path": "config.logo_url", "value": ""}
//	  }
//	}
type UploadFile struct {
	// Loading is the data path that is true while a file is being chosen or
	// uploaded, e.g. the "busy" path of the select action.
	Loading string `json:"loading,omitempty"`
}

func init() {
	// Built by panelBuilder.uploadFile; the entry provides the props type for
	// Components and the schema.
	registry[uploadFileType] = entry{props: reflect.TypeFor[UploadFile]()}
	modelProps[uploadFileType] = ""
	nodeEvents[uploadFileType] = []string{"remove", "select"}
}

// uploadFile builds alpine.UploadFile, whose props are Alpine expressions,
// from the node's data paths and actions so panels never supply script.
func (b *panelBuilder) uploadFile(n *Node) (templ.Component, error) {
	var p UploadFile
	if len(n.Props) > 0 {
		if err := decodeStrict(n.Props, &p); err != nil {
			return nil, fmt.Errorf("%s props: %w", n.Component, err)
		}
	}
	if len(n.Bind) > 0 || len(n.Children) > 0 {
		return nil, fmt.Errorf("%s: bind and children are not supported", n.Component)
	}
	if n.Model == "" {
		return nil, fmt.Errorf("%s: model is required", n.Component)
	}
	model, inLoop, err := b.livePath(n.Model)
	if err != nil {
		return nil, fmt.Errorf("%s model: %w", n.Component, err)
	}
	if !inLoop {
		if err := b.writable(n.Model); err != nil {
			return nil, fmt.Errorf("%s model: %w", n.Component, err)
		}
		if _, err := lookup(b.data, n.Model); err != nil {
			return nil, fmt.Errorf("%s model: %w", n.Component, err)
		}
	}
	loading := "false"
	if p.Loading != "" {
		if !safePath(p.Loading) {
			return nil, fmt.Errorf("%s loading: %q is not a data path", n.Component, p.Loading)
		}
		loading = alpinePath(p.Loading)
	}
	handlers := map[string]string{}
	for event, raw := range n.On {
		if !slices.Contains(nodeEvents[uploadFileType], event) {
			return nil, fmt.Errorf("%s on: unknown event %q, expected select or remove", n.Component, event)
		}
		h, err := b.actions(event, raw)
		if err != nil {
			return nil, fmt.Errorf("%s on: %w", n.Component, err)
		}
		handlers[event] = h
	}
	return alpine.UploadFile(props.UploadFile{
		XModel:   model,
		Loading:  loading,
		OnSelect: handlers["select"],
		OnRemove: handlers["remove"],
	}), nil
}
