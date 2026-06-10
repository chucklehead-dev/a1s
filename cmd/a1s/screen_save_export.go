package main

import (
	"encoding/json"
	"fmt"
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
	"os"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chucklehead-dev/a1s/internal/tui/form"
)

type saveExportColumnMode int

const (
	saveExportShownColumns saveExportColumnMode = iota
	saveExportAllProperties
)

// saveExportScreen collects the JSONL export path and column mode.
type saveExportScreen struct {
	form             form.Model
	mode             saveExportColumnMode
	warning          bool
	warningDismissed bool
	warningThreshold int
	job              saveExportJob
	width            int
}

const saveExportPathField = "path"

type saveExportJob struct {
	active          bool
	id              int
	path            string
	total           int
	written         int
	detailsRequired int
	fetched         int
	pending         map[resourceRef]struct{}
	file            *os.File
	encoder         *json.Encoder
}

func newSaveExportScreen() saveExportScreen {
	f := form.New([]form.FieldSpec{{Name: saveExportPathField, Placeholder: "a1s-export.jsonl"}})
	return saveExportScreen{form: f, mode: saveExportShownColumns}
}

func (s *saveExportScreen) open(defaultPath string) tea.Cmd {
	s.form.SetValue(saveExportPathField, defaultPath)
	s.form.CursorEnd(saveExportPathField)
	s.mode = saveExportShownColumns
	s.warning = false
	s.warningDismissed = false
	s.warningThreshold = 0
	s.closeJob()
	return s.form.Focus(saveExportPathField)
}

func (s *saveExportScreen) setSize(w, h int) {
	s.width = w
	inputW := w - 4
	if inputW < 1 {
		inputW = 1
	}
	s.form.SetWidth(inputW)
}

func (s *saveExportScreen) update(m *model, msg tea.Msg) tea.Cmd {
	keyMsg, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if s.job.active {
			return nil
		}
		if s.warning {
			switch keyMsg.String() {
			case "enter":
				return s.export(m)
			case " ", "space":
				s.warningDismissed = !s.warningDismissed
				return nil
			case "esc":
				m.closeOverlay()
				m.status = "export cancelled"
				return nil
			}
			if keyMsg.Key().Code == tea.KeySpace {
				s.warningDismissed = !s.warningDismissed
				return nil
			}
			return nil
		}
		switch keyMsg.String() {
		case "tab", "shift+tab":
			s.toggleMode()
			return nil
		case "enter":
			return s.submit(m)
		case "esc":
			m.closeOverlay()
			m.status = "export cancelled"
			return nil
		}
	}
	return s.form.Update(msg)
}

func (s *saveExportScreen) toggleMode() {
	if s.mode == saveExportShownColumns {
		s.mode = saveExportAllProperties
		return
	}
	s.mode = saveExportShownColumns
}

func (s *saveExportScreen) submit(m *model) tea.Cmd {
	path := strings.TrimSpace(s.form.Value(saveExportPathField))
	if path == "" {
		m.status = "⚠ export path is required"
		return nil
	}
	if s.shouldWarn(m) {
		cfg := m.cfg.BulkWarningConfig()
		s.warning = true
		s.warningDismissed = cfg.DismissedDefault
		s.warningThreshold = cfg.InitialThreshold
		s.form.Blur()
		m.status = ""
		return nil
	}
	return s.export(m)
}

func (s *saveExportScreen) shouldWarn(m *model) bool {
	if s.warning {
		return false
	}
	cfg := m.cfg.BulkWarningConfig()
	if cfg.DismissedDefault {
		return false
	}
	return len(m.browse.List.IDs) >= cfg.InitialThreshold
}

func (s *saveExportScreen) export(m *model) tea.Cmd {
	path := strings.TrimSpace(s.form.Value(saveExportPathField))
	if s.mode == saveExportAllProperties {
		// Always the async job, even with every detail cached: the job's flush
		// loop writes cache-only rows and finishes synchronously in that case,
		// while any cache miss is fetched through the priority lane instead of
		// blocking the Update goroutine on a direct AWS call.
		return m.startAllPropertiesExportJob(path)
	}
	count, err := m.exportShownColumnsJSONL(path)
	if err != nil {
		m.showErrorModal("Export failed", err, m.resourceErrorFields("ExportResources", "", m.browseScope(), errorModalField{Label: "path", Value: path})...)
		return nil
	}
	s.warning = false
	m.closeOverlay()
	m.status = "exported " + pluralize(count, "row") + " to " + path
	return nil
}

func (s *saveExportScreen) startJob(path string, file *os.File, total int, missing []resourceRef) int {
	s.closeJob()
	pending := make(map[resourceRef]struct{}, len(missing))
	for _, ref := range missing {
		pending[ref] = struct{}{}
	}
	s.job = saveExportJob{
		active:          true,
		id:              s.job.id + 1,
		path:            path,
		total:           total,
		detailsRequired: len(pending),
		pending:         pending,
		file:            file,
		encoder:         json.NewEncoder(file),
	}
	s.warning = false
	s.form.Blur()
	return s.job.id
}

func (s *saveExportScreen) closeJob() error {
	var err error
	if s.job.file != nil {
		err = s.job.file.Close()
	}
	id := s.job.id
	s.job = saveExportJob{id: id}
	return err
}

func (s *saveExportScreen) view(m *model) string {
	if s.job.active {
		return s.progressView(m)
	}
	if s.warning {
		checked := " "
		if s.warningDismissed {
			checked = "x"
		}
		lines := []string{
			accentStyle.Render("Large Export"),
			"",
			fmt.Sprintf("%s meets warning threshold %d", pluralize(len(m.browse.List.IDs), "loaded row"), s.warningThreshold),
			"",
			fmt.Sprintf("[%s] dismiss further warnings for this batch", checked),
			"",
			dimStyle.Render("enter continue | space toggle | esc cancel"),
		}
		return lipgloss.JoinVertical(lipgloss.Left, lines...)
	}
	mode := "shown columns"
	if s.mode == saveExportAllProperties {
		mode = "all properties"
	}
	lines := []string{
		accentStyle.Render("Save / Export"),
		"",
		dimStyle.Render("Path"),
		s.form.InputView(saveExportPathField),
		"",
		dimStyle.Render("Mode"),
		mode,
		"",
		dimStyle.Render("enter export | tab mode | esc cancel"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (s *saveExportScreen) progressView(m *model) string {
	total := s.job.total
	if total < 1 {
		total = 1
	}
	lines := []string{
		accentStyle.Render("Exporting All Properties"),
		"",
		dimStyle.Render(m.spinner.View() + " fetching missing details and writing JSONL"),
		"",
		exportProgressBar(s.job.written, total, modalContentWidth(s.width)-2),
		fmt.Sprintf("%s of %s exported", strconv.Itoa(s.job.written), pluralize(total, "row")),
		fmt.Sprintf("%s of %s fetched", strconv.Itoa(s.job.fetched), pluralize(s.job.detailsRequired, "detail")),
		"",
		dimStyle.Render("please wait"),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func exportProgressBar(done, total, width int) string {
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
		progress.WithColors(lipgloss.Color(active.TitleScope)),
	)
	return bar.ViewAs(pct)
}

func (s *saveExportScreen) helpBindings(m *model) []key.Binding {
	if s.job.active {
		return nil
	}
	return []key.Binding{m.browse.Session.Keys.Select, appkeys.FieldSwitch, m.browse.Session.Keys.Back}
}

func pluralize(n int, singular string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + singular + "s"
}
