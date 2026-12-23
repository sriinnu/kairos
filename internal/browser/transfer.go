package browser

import (
	"encoding/json"
	"errors"

	"github.com/kairos/internal/transfer"
)

// maxPartBytes keeps an answer under the 1 MB that the browser accepts, also once
// it is written as base64.
const maxPartBytes = 600 * 1024

// Transfer is a request to move everything to or from another computer.
type Transfer struct {
	File    string           `json:"file"`    // previewAll, importAll: its text
	Options transfer.Options `json:"options"` // importAll
	Before  string           `json:"before"`  // undoImportAll: what importAll answered
	Part    int              `json:"part"`    // exportAll: from 0
	Browser json.RawMessage  `json:"browser"` // all but previewAll: what the extension keeps
}

// ExportPart is a piece of the file. All pieces have to be asked for over one
// connection.
type ExportPart struct {
	Name  string `json:"name"`
	Parts int    `json:"parts"`
	Data  []byte `json:"data"`
}

// SetTransfer lets the extension export and import everything.
func (s *Service) SetTransfer(k *transfer.Kairos) { s.transfer.kairos = k }

type transferState struct {
	kairos *transfer.Kairos
	name   string
	file   []byte
}

func (s *Service) exportAll(req Transfer) (*ExportPart, error) {
	t := &s.transfer
	if req.Part == 0 {
		file, err := t.kairos.Export(req.Browser, s.now())
		if err != nil {
			return nil, err
		}
		t.file, t.name = file, transfer.FileName(s.now())
	}
	parts := (len(t.file) + maxPartBytes - 1) / maxPartBytes
	if req.Part < 0 || req.Part >= parts {
		return nil, errors.New("the export was interrupted, so start it again")
	}
	from := req.Part * maxPartBytes
	return &ExportPart{Name: t.name, Parts: parts, Data: t.file[from:min(from+maxPartBytes, len(t.file))]}, nil
}

// handleTransfer answers without the status. The plan may have changed, so that
// has to be asked for in a new connection.
func (s *Service) handleTransfer(action string, req Transfer) (res Response, err error) {
	if s.transfer.kairos == nil {
		return res, errors.New("moving to another computer isn't set up")
	}
	switch action {
	case "exportAll":
		res.ExportPart, err = s.exportAll(req)
	case "previewAll":
		res.Preview, err = s.transfer.kairos.Preview([]byte(req.File), s.now())
	case "importAll":
		res.Moved, err = s.transfer.kairos.Import([]byte(req.File), req.Options, req.Browser, s.now())
	case "undoImportAll":
		res.Moved, err = s.transfer.kairos.Undo(req.Before, req.Browser, s.now())
	}
	return res, err
}
