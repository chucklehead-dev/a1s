package mutate

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/app/browse"
	"github.com/chucklehead-dev/a1s/internal/app/keys"
	"github.com/chucklehead-dev/a1s/internal/tui/form"
	tuimodal "github.com/chucklehead-dev/a1s/internal/tui/modal"
)

// SaveExportColumnMode selects what each JSONL row contains.
type SaveExportColumnMode int

const (
	SaveExportShownColumns SaveExportColumnMode = iota
	SaveExportAllProperties
)

// SaveExportScreen collects the JSONL export path and column mode.
type SaveExportScreen struct {
	form             form.Model
	Mode             SaveExportColumnMode
	Warning          bool
	WarningDismissed bool
	warningThreshold int
	Job              SaveExportJob
	width            int
}

const saveExportPathField = "path"

type SaveExportJob struct {
	Active          bool
	ID              int
	Path            string
	Total           int
	Written         int
	DetailsRequired int
	Fetched         int
	Pending         map[browse.Ref]struct{}
	file            *os.File
	encoder         *json.Encoder
}

func NewSaveExportScreen() SaveExportScreen {
	f := form.New([]form.FieldSpec{{Name: saveExportPathField, Placeholder: "a1s-export.jsonl"}})
	return SaveExportScreen{form: f, Mode: SaveExportShownColumns}
}

func (s *SaveExportScreen) Open(defaultPath string) tea.Cmd {
	s.form.SetValue(saveExportPathField, defaultPath)
	s.form.CursorEnd(saveExportPathField)
	s.Mode = SaveExportShownColumns
	s.Warning = false
	s.WarningDismissed = false
	s.warningThreshold = 0
	s.closeJob()
	return s.form.Focus(saveExportPathField)
}

func (s *SaveExportScreen) SetSize(w, h int) {
	s.width = w
	inputW := w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

// UpdateSaveExport drives the path/mode form, the large-export warning, and
// the running job's esc cancel (all other keys are ignored while the job
// runs). It lives on Component because submit reaches the export machinery.
func (c *Component) UpdateSaveExport(h Host, msg tea.Msg) tea.Cmd {
	s := &c.SaveExport
	keyMsg, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if s.Job.Active {
			if keyMsg.String() == "esc" {
				return c.cancelExportJob(h)
			}
			return nil
		}
		if s.Warning {
			switch keyMsg.String() {
			case "enter":
				return c.export(h)
			case " ", "space":
				s.WarningDismissed = !s.WarningDismissed
				return nil
			case "esc":
				h.CloseOverlay()
				h.SetStatus("export cancelled")
				return nil
			}
			if keyMsg.Key().Code == tea.KeySpace {
				s.WarningDismissed = !s.WarningDismissed
				return nil
			}
			return nil
		}
		switch keyMsg.String() {
		case "tab", "shift+tab":
			s.toggleMode()
			return nil
		case "enter":
			return c.submit(h)
		case "esc":
			h.CloseOverlay()
			h.SetStatus("export cancelled")
			return nil
		}
	}
	return s.form.Update(msg)
}

// PathValue is the transient path-field text (whole-model tests).
func (s *SaveExportScreen) PathValue() string { return s.form.Value(saveExportPathField) }

// TextEntryFocused reports whether the path field captures text entry (the
// registry's text-entry gate).
func (s *SaveExportScreen) TextEntryFocused() bool { return s.form.Focused(saveExportPathField) }

func (s *SaveExportScreen) toggleMode() {
	if s.Mode == SaveExportShownColumns {
		s.Mode = SaveExportAllProperties
		return
	}
	s.Mode = SaveExportShownColumns
}

func (c *Component) submit(h Host) tea.Cmd {
	s := &c.SaveExport
	path := strings.TrimSpace(s.form.Value(saveExportPathField))
	if path == "" {
		h.SetStatus("⚠ export path is required")
		return nil
	}
	if c.shouldWarnSaveExport(h) {
		cfg := c.Session.BulkWarnings
		s.Warning = true
		s.WarningDismissed = cfg.DismissedDefault
		s.warningThreshold = cfg.InitialThreshold
		s.form.Blur()
		h.SetStatus("")
		return nil
	}
	return c.export(h)
}

func (c *Component) shouldWarnSaveExport(h Host) bool {
	if c.SaveExport.Warning {
		return false
	}
	cfg := c.Session.BulkWarnings
	if cfg.DismissedDefault {
		return false
	}
	return len(h.Browse().List.IDs) >= cfg.InitialThreshold
}

func (c *Component) export(h Host) tea.Cmd {
	s := &c.SaveExport
	path := strings.TrimSpace(s.form.Value(saveExportPathField))
	if s.Mode == SaveExportAllProperties {
		// Always the async job, even with every detail cached: the job's flush
		// loop writes cache-only rows and finishes synchronously in that case,
		// while any cache miss is fetched through the priority lane instead of
		// blocking the Update goroutine on a direct AWS call.
		return c.StartAllPropertiesExportJob(h, path)
	}
	count, err := c.ExportShownColumnsJSONL(h, path)
	if err != nil {
		h.ShowError("Export failed", "ExportResources", "", h.Snapshot().Scope, err, ErrorField{Label: "path", Value: path})
		return nil
	}
	s.Warning = false
	h.CloseOverlay()
	h.SetStatus("exported " + Pluralize(count, "row") + " to " + path)
	return nil
}

func (s *SaveExportScreen) startJob(path string, file *os.File, total int, missing []browse.Ref) int {
	s.closeJob()
	pending := make(map[browse.Ref]struct{}, len(missing))
	for _, ref := range missing {
		pending[ref] = struct{}{}
	}
	s.Job = SaveExportJob{
		Active:          true,
		ID:              s.Job.ID + 1,
		Path:            path,
		Total:           total,
		DetailsRequired: len(pending),
		Pending:         pending,
		file:            file,
		encoder:         json.NewEncoder(file),
	}
	s.Warning = false
	s.form.Blur()
	return s.Job.ID
}

func (s *SaveExportScreen) closeJob() error {
	var err error
	if s.Job.file != nil {
		err = s.Job.file.Close()
	}
	id := s.Job.ID
	s.Job = SaveExportJob{ID: id}
	return err
}

func (s *SaveExportScreen) View(h Host) string {
	st := h.Session().Styles
	if s.Job.Active {
		return s.progressView(h)
	}
	if s.Warning {
		checked := " "
		if s.WarningDismissed {
			checked = "x"
		}
		lines := []string{
			st.Accent.Render("Large Export"),
			"",
			fmt.Sprintf("%s meets warning threshold %d", Pluralize(len(h.Browse().List.IDs), "loaded row"), s.warningThreshold),
			"",
			fmt.Sprintf("[%s] dismiss further warnings for this batch", checked),
			"",
			st.Dim.Render("enter continue | space toggle | esc cancel"),
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	mode := "shown columns"
	if s.Mode == SaveExportAllProperties {
		mode = "all properties"
	}
	lines := []string{
		st.Accent.Render("Save / Export"),
		"",
		st.Dim.Render("Path"),
		s.form.InputView(saveExportPathField),
		"",
		st.Dim.Render("Mode"),
		mode,
		"",
		st.Dim.Render("enter export | tab mode | esc cancel"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *SaveExportScreen) progressView(h Host) string {
	st := h.Session().Styles
	total := s.Job.Total
	if total < 1 {
		total = 1
	}
	lines := []string{
		st.Accent.Render("Exporting All Properties"),
		"",
		st.Dim.Render(h.SpinnerView() + " fetching missing details and writing JSONL"),
		"",
		exportProgressBar(s.Job.Written, total, tuimodal.ContentWidth(s.width)-2, st.ProgressFill),
		fmt.Sprintf("%s of %s exported", strconv.Itoa(s.Job.Written), Pluralize(total, "row")),
		fmt.Sprintf("%s of %s fetched", strconv.Itoa(s.Job.Fetched), Pluralize(s.Job.DetailsRequired, "detail")),
		"",
		st.Dim.Render("esc cancel"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func exportProgressBar(done, total, width int, fill string) string {
	if total < 1 {
		total = 1
	}
	if width < 16 {
		width = 16
	}
	if width > 52 {
		width = 52
	}
	pct := float64(done) / float64(total)
	bar := progress.New(
		progress.WithWidth(width),
		progress.WithoutPercentage(),
		progress.WithFillCharacters(progress.DefaultFullCharFullBlock, progress.DefaultEmptyCharBlock),
		progress.WithColors(lipgloss.Color(fill)),
	)
	return bar.ViewAs(pct)
}

func (s *SaveExportScreen) HelpBindings(h Host) []key.Binding {
	if s.Job.Active {
		return []key.Binding{key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel export"))}
	}
	return []key.Binding{h.Session().Keys.Select, keys.FieldSwitch, h.Session().Keys.Back}
}

func Pluralize(n int, singular string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + singular + "s"
}
