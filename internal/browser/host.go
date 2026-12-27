package browser

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"

	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/transfer"
	"github.com/kairos/internal/work"
)

// maxMessageBytes is the most that a browser sends. A file with everything from
// many years comes in one message.
const maxMessageBytes = 64 * 1024 * 1024

// Native messaging limits host replies to 1 MiB, including JSON escaping.
const maxReplyBytes = 1 << 20

// Request is one message from the extension.
type Request struct {
	Action       string   `json:"action"`
	ID           string   `json:"id"`           // stop, delete, deleteLeave, addBreak, deleteBreak: the entry
	At           string   `json:"at"`           // start, stop: optional HH:MM
	LunchMinutes int      `json:"lunchMinutes"` // stop, switchProject; negative for the usual lunch
	Date         string   `json:"date"`         // all but status, start and stop: YYYY-MM-DD
	Session      Session  `json:"session"`      // save
	Leave        NewLeave `json:"leave"`        // addLeave
	Unit         string   `json:"unit"`         // report: week, month or year
	Break        Break    `json:"break"`        // startBreak: its kind, addBreak: its times

	Settings *work.Schedule `json:"settings"` // saveSettings
	From     string         `json:"from"`     // saveSettings: their first day
	Balance  *NewBalance    `json:"balance"`  // saveBalance

	Country *tracker.Country `json:"country"` // saveCountry
	Holiday *Holiday         `json:"holiday"` // saveHoliday, deleteHoliday
	Import  Import           `json:"import"`  // import
	Undo    Imported         `json:"undo"`    // undoImport: what import answered

	LeaveTimes []storage.LeaveTimes `json:"leaveTimes"` // addLeaveTimes

	Project string `json:"project"` // start, switchProject, renameProject
	Whole   bool   `json:"whole"`   // switchProject: since the start, not from now on
	NewName string `json:"newName"` // renameProject; empty for no project

	Format *tracker.Format `json:"format"` // saveFormat
	Folder string          `json:"folder"` // saveBackupFolder; empty for none

	Transfer Transfer `json:"transfer"` // exportAll, previewAll, importAll, undoImportAll

	Account AccountRules `json:"account"` // saveAccount, removeAccount: its type
	Preset  string       `json:"preset"`  // addPreset: a country code

	Limits *tracker.LimitChoice `json:"limits"` // saveLimits

	Deletion int64 `json:"deletion"` // undoDelete: what the deletion answered
}

// Response carries what the action asked for, or an error.
type Response struct {
	Status    *Status    `json:"status,omitempty"`
	Day       *Day       `json:"day,omitempty"`
	Report    *Report    `json:"report,omitempty"`
	Dashboard *Dashboard `json:"dashboard,omitempty"`
	Balance   *Balance   `json:"balance,omitempty"`
	Holidays  *Holidays  `json:"holidays,omitempty"`
	Imported  *Imported  `json:"imported,omitempty"`
	Before    string     `json:"before,omitempty"` // addLeaveTimes: the backup
	Backup    *Backup    `json:"backup,omitempty"`

	ExportPart *ExportPart       `json:"exportPart,omitempty"`
	Preview    *transfer.Preview `json:"preview,omitempty"`
	Moved      *transfer.Result  `json:"moved,omitempty"`
	Accounts   *Accounts         `json:"accounts,omitempty"`
	Limits     *LimitSettings    `json:"limits,omitempty"`

	// Deletion undoes what was just deleted.
	Deletion int64 `json:"deletion,omitempty"`

	Error string `json:"error,omitempty"`

	// Version is on every answer. An extension from a store updates by itself, the
	// program doesn't.
	Version string `json:"version"`
}

// Serve answers messages until the browser closes the pipe. Nothing else may
// write to out: the browser drops the connection on any stray output.
func Serve(in io.Reader, out io.Writer, handle func(Request) (Response, error)) error {
	for {
		var size uint32
		if err := binary.Read(in, binary.LittleEndian, &size); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if size > maxMessageBytes {
			return fmt.Errorf("message of %d bytes is too large", size)
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(in, body); err != nil {
			return err
		}

		var req struct {
			Request
			ClientVersion string `json:"clientVersion"`
			PairToken     string `json:"pairToken"`
		}
		var res Response
		err := json.Unmarshal(body, &req)
		if err == nil {
			// Check every frame so reinstalling or disconnecting also revokes open ports.
			if req.ClientVersion != Version || !paired(req.PairToken) {
				err = fmt.Errorf("Run kairos browser install from the latest Kairos folder and reload its extension")
			} else {
				res, err = handle(req.Request)
			}
		}
		if err != nil {
			res = Response{Error: err.Error()}
		}

		reply, err := encodeReply(res)
		if err != nil {
			return err
		}
		framed := binary.LittleEndian.AppendUint32(nil, uint32(len(reply)))
		if _, err := out.Write(append(framed, reply...)); err != nil {
			return err
		}
	}
}

func encodeReply(res Response) ([]byte, error) {
	res.Version = Version
	reply, err := json.Marshal(res)
	if err != nil || len(reply) <= maxReplyBytes {
		return reply, err
	}
	// Limit suggestions to recent projects without changing the saved names.
	if res.Status != nil {
		status := *res.Status
		res.Status = &status
		for len(status.Projects) > 0 {
			status.Projects = status.Projects[:len(status.Projects)/2]
			reply, err = json.Marshal(res)
			if err != nil || len(reply) <= maxReplyBytes {
				return reply, err
			}
		}
	}
	return json.Marshal(Response{Version: Version, Error: "This reply is too large for the browser. Use the Kairos CLI to review your data."})
}

// Handle runs one request. Every answer that can change the totals carries the
// status, so the popup and its badge stay right. Whatever is deleted can be undone.
func (s *Service) Handle(req Request) (res Response, err error) {
	switch req.Action {
	case "undoImport":
		// It can be a lot at once, so there is a copy of everything too.
		if _, err := s.backups.Before("undo-import", s.now()); err != nil {
			return res, err
		}
	case "delete", "deleteLeave", "deleteBreak", "deleteHoliday", "removeAccount":
	default:
		return s.handle(req)
	}
	deletion, err := s.db.Deleting(func() error {
		res, err = s.handle(req)
		return err
	})
	res.Deletion = deletion
	return res, err
}

func (s *Service) handle(req Request) (res Response, err error) {
	switch req.Action {
	case "status":
	case "start":
		err = s.Start(req.At, req.Project)
	case "stop":
		err = s.Stop(req.ID, req.At, req.LunchMinutes)
	case "switchProject":
		err = s.SwitchProject(req.ID, req.Project, req.Whole, req.LunchMinutes)
	case "renameProject":
		err = s.tracker.RenameProject(req.Project, req.NewName)
	case "day":
	case "save":
		err = s.Save(req.Date, req.Session)
	case "delete":
		err = s.db.DeleteSession(req.ID)
	case "undoDelete":
		if _, err = s.db.UndoDeletion(req.Deletion); err == nil {
			err = s.tracker.Load(s.now())
		}
	case "addLeave":
		err = s.AddLeave(req.Date, req.Leave)
	case "deleteLeave":
		err = s.db.DeleteLeave(req.ID)
	case "startBreak":
		err = s.tracker.StartBreak(req.Break.Kind, s.now())
	case "endBreak":
		err = s.tracker.EndBreak(s.now())
	case "addBreak":
		err = s.AddBreak(req.ID, req.Break)
	case "deleteBreak":
		err = s.tracker.DeleteBreak(req.ID)
	case "saveSettings":
		err = s.SaveSettings(req.Settings, req.From)
	case "saveBalance":
		err = s.SaveBalance(req.Balance)
	case "saveCountry":
		if req.Country == nil {
			return res, fmt.Errorf("there is no country to save")
		}
		err = s.tracker.SetCountry(*req.Country, s.now())
	case "saveFormat":
		if req.Format == nil {
			return res, fmt.Errorf("there is no format to save")
		}
		err = s.tracker.SetFormat(*req.Format, s.now())
	case "saveHoliday":
		err = s.SaveHoliday(req.Holiday)
	case "deleteHoliday":
		err = s.DeleteHoliday(req.Holiday)
	case "import":
		if res.Imported, err = s.Import(req.Import); err == nil {
			err = s.tracker.Load(s.now())
		}
	case "addLeaveTimes":
		res.Before, err = s.AddLeaveTimes(req.LeaveTimes)
	case "undoImport":
		if err = s.UndoImport(req.Undo); err == nil {
			err = s.tracker.Load(s.now())
		}
	case "backup", "backupNow", "saveBackupFolder":
		if req.Action == "backupNow" {
			err = s.backups.Now(s.now())
		} else if req.Action == "saveBackupFolder" {
			err = s.backups.SetFolder(req.Folder, s.now())
		}
		if err == nil {
			res.Backup, err = s.Backup()
		}
		return res, err
	case "exportAll", "previewAll", "importAll", "undoImportAll":
		return s.handleTransfer(req.Action, req.Transfer)
	case "accounts", "saveAccount", "removeAccount", "addPreset":
		res.Accounts, err = s.accounts(req)
		return res, err
	case "limits", "saveLimits":
		res.Limits, err = s.limitSettings(req)
		return res, err
	case "holidays":
		res.Holidays, err = s.Holidays(req.Date)
		return res, err
	case "balance":
		res.Balance, err = s.Balance()
		return res, err
	case "dashboard":
		res.Dashboard, err = s.Dashboard(req.Unit, req.Date)
		return res, err
	case "report":
		res.Report, err = s.Report(req.Unit, req.Date)
		return res, err
	default:
		err = fmt.Errorf("unknown action %q", req.Action)
	}
	if err != nil {
		return res, err
	}
	if req.Date != "" {
		if res.Day, err = s.Day(req.Date); err != nil {
			return res, err
		}
	}
	res.Status, err = s.Status()
	return res, err
}
