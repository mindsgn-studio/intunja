package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/engine"
	"github.com/mindsgn-studio/intunja/core/settings"
)

// View types
type viewType int

const (
	viewMain viewType = iota
	viewTorrentDetails
	viewSettings
	viewAddTorrent
)

// defaultVersion is shown when the binary was built without -ldflags.
const defaultVersion = "v0.0.0-dev"

// torrentBackend is the part of the shared downloads manager the TUI needs.
// *downloads.Manager implements it; tests use a small fake.
type torrentBackend interface {
	Poll() ([]downloads.Row, []downloads.Event)
	Settings() settings.Settings
	AddMagnet(rawURI, destination string) (downloads.Row, error)
	AddTorrentFile(path, destination string) (downloads.Row, error)
	Start(ih string) error
	Stop(ih string) error
	Delete(ih string, deleteFiles bool) error
	Destination(ih string) string
	Magnet(ih string) string
}

// Model represents the CLI application state
type Model struct {
	// Shared downloads manager (settings, queue, engine, persistence).
	backend torrentBackend

	// version is injected at build time and shown in the title.
	version string

	// UI State
	currentView viewType
	width       int
	height      int

	// Torrent list
	rows          []downloads.Row
	rowByHash     map[string]downloads.Row
	selectedIdx   int
	selectedInfo  string   // Track selected torrent by info hash
	torrentKeys   []string // Ordered list of info hashes
	pendingDelete string   // infohash awaiting a second 'd' to confirm, "" if none

	// Components
	mainTable   table.Model
	progressBar progress.Model
	textInput   textinput.Model

	// Input state
	inputMode   bool
	inputPrompt string

	// Error/success messages
	statusMsg   string
	statusStyle lipgloss.Style

	// Styles
	styles Styles
}

// Styles contains lipgloss styles
type Styles struct {
	Title     lipgloss.Style
	Subtitle  lipgloss.Style
	StatusBar lipgloss.Style
	Help      lipgloss.Style
	Input     lipgloss.Style
	Error     lipgloss.Style
	Success   lipgloss.Style
}

func defaultStyles() Styles {
	return Styles{
		Title: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#00D9FF")).
			MarginBottom(1),
		Subtitle: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#888888")),
		StatusBar: lipgloss.NewStyle().
			Background(lipgloss.Color("#00D9FF")).
			Foreground(lipgloss.Color("#000000")).
			Padding(0, 1),
		Help: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#888888")).
			MarginTop(1),
		Input: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#00D9FF")).
			Padding(0, 1),
		Error: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FF0000")).
			Bold(true),
		Success: lipgloss.NewStyle().
			Foreground(lipgloss.Color("#00FF00")).
			Bold(true),
	}
}

// NewModel creates a new CLI model backed by the shared downloads manager.
func NewModel(b torrentBackend) Model {
	return newModel(b, defaultVersion)
}

func newModel(b torrentBackend, version string) Model {
	if version == "" {
		version = defaultVersion
	}
	// Create table
	columns := []table.Column{
		{Title: "Name", Width: 40},
		{Title: "Progress", Width: 10},
		{Title: "Size", Width: 12},
		{Title: "Down", Width: 12},
		{Title: "Status", Width: 18},
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithFocused(true),
		table.WithHeight(15),
	)

	// Style table
	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("#00D9FF")).
		BorderBottom(true).
		Bold(true)
	s.Selected = s.Selected.
		Foreground(lipgloss.Color("#FFFFFF")).
		Background(lipgloss.Color("#7C3AED")).
		Bold(true)
	t.SetStyles(s)

	// Create progress bar
	prog := progress.New(
		progress.WithDefaultGradient(),
		progress.WithWidth(50),
	)

	// Create text input
	ti := textinput.New()
	ti.Placeholder = "Enter text..."
	ti.CharLimit = 8192
	ti.Width = 80

	return Model{
		backend:     b,
		version:     version,
		currentView: viewMain,
		rowByHash:   map[string]downloads.Row{},
		mainTable:   t,
		progressBar: prog,
		textInput:   ti,
		styles:      defaultStyles(),
	}
}

// Init initializes the model
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		tickCmd(),
		tea.EnterAltScreen,
	)
}

// Update handles messages
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		if m.inputMode {
			return m.handleInputMode(msg)
		}
		return m.handleKeyPress(msg)

	case tickMsg:
		m.updateTorrentStats()
		return m, tickCmd()
	}

	// Update appropriate component based on mode
	if m.inputMode {
		m.textInput, cmd = m.textInput.Update(msg)
		return m, cmd
	}

	if m.currentView == viewMain {
		// Update table and sync cursor position
		m.mainTable, cmd = m.mainTable.Update(msg)

		// Get cursor from table and ensure it's valid
		cursor := m.mainTable.Cursor()
		if cursor >= 0 && cursor < len(m.torrentKeys) {
			m.selectedIdx = cursor
		} else if len(m.torrentKeys) > 0 {
			// Cursor out of bounds, reset to valid position
			m.selectedIdx = 0
			m.mainTable.SetCursor(0)
		} else {
			// No torrents
			m.selectedIdx = 0
		}

		return m, cmd
	}

	return m, nil
}

// View renders the UI
func (m Model) View() string {
	if m.inputMode {
		return m.renderInputMode()
	}

	switch m.currentView {
	case viewMain:
		return m.renderMainView()
	case viewTorrentDetails:
		return m.renderDetailsView()
	case viewSettings:
		return m.renderSettingsView()
	default:
		return "Unknown view"
	}
}

func (m Model) renderMainView() string {
	title := m.styles.Title.Render("🌊 Intunja: " + m.version)

	s := m.backend.Settings()
	var down, up float32
	active := 0
	for _, r := range m.rows {
		if r.Started && !r.Queued {
			active++
			down += r.DownloadRate
			up += r.UploadRate
		}
	}
	subtitle := m.styles.Subtitle.Render(fmt.Sprintf(
		"Active: %d/%d | Down: %s/s | Up: %s/s | Download Dir: %s | Port: %d",
		active,
		s.MaxConcurrent,
		formatBytes(int64(down)),
		formatBytes(int64(up)),
		s.DownloadDir,
		s.IncomingPort,
	))

	rows := m.buildRows()

	tableView := m.mainTable.View()

	// Show message if no torrents
	emptyMsg := ""
	if len(rows) == 0 {
		emptyMsg = m.styles.Subtitle.Render("\nNo active torrents. Press [m] to add a magnet link or [a] to add a torrent file.\n")
	}

	// Status message
	status := ""
	if m.statusMsg != "" {
		status = m.statusStyle.Render(m.statusMsg) + "\n"
	}

	help := m.styles.Help.Render(
		"[a] Add  [m] Magnet  [Enter] Details  [s] Start  [p] Pause  [d] Delete  [c] Config  [q] Quit",
	)

	return lipgloss.JoinVertical(
		lipgloss.Left,
		title,
		subtitle,
		emptyMsg,
		"",
		tableView,
		"",
		status,
		help,
	)
}

// renderDetailsView shows detailed info for selected torrent
func (m Model) renderDetailsView() string {
	// Validate selection bounds
	if m.selectedIdx < 0 || m.selectedIdx >= len(m.torrentKeys) {
		return m.styles.Error.Render("No torrent selected\n\nPress [Esc] to go back")
	}

	key := m.torrentKeys[m.selectedIdx]
	t, ok := m.rowByHash[key]

	// Check if torrent still exists
	if !ok {
		return m.styles.Error.Render("Torrent no longer exists\n\nPress [Esc] to go back")
	}

	name := t.Name
	if name == "" {
		name = t.InfoHash
	}
	title := m.styles.Title.Render("Torrent Details: " + sanitizeText(name))

	info := lipgloss.JoinVertical(
		lipgloss.Left,
		fmt.Sprintf("Info Hash: %s", t.InfoHash),
		fmt.Sprintf("Progress: %s %.1f%%", m.progressBar.ViewAs(float64(t.Percent)/100.0), t.Percent),
		fmt.Sprintf("Size: %s", formatBytes(t.Size)),
		fmt.Sprintf("Downloaded: %s", formatBytes(t.Downloaded)),
		fmt.Sprintf("Download Rate: %s/s", formatBytes(int64(t.DownloadRate))),
		fmt.Sprintf("Upload Rate: %s/s", formatBytes(int64(t.UploadRate))),
		fmt.Sprintf("Peers: %d (seeders: %d)", t.Peers, t.Seeders),
		fmt.Sprintf("Status: %s", t.Status),
		fmt.Sprintf("Destination: %s", m.backend.Destination(t.InfoHash)),
		"",
		fmt.Sprintf("Files: %d", len(t.Files)),
	)

	// Show files if available
	if len(t.Files) > 0 && len(t.Files) <= 20 {
		info += "\n\nFiles:\n"
		for i, f := range t.Files {
			if i >= 10 {
				info += fmt.Sprintf("  ... and %d more files\n", len(t.Files)-10)
				break
			}
			info += fmt.Sprintf("  [%.0f%%] %s (%s)\n",
				f.Percent,
				truncate(filepath.Base(f.Path), 60),
				formatBytes(f.Size))
		}
	}

	help := m.styles.Help.Render("[esc] Back  [s] Start  [p] Pause  [d] Delete")

	return lipgloss.JoinVertical(
		lipgloss.Left,
		title,
		"",
		info,
		"",
		help,
	)
}

// renderSettingsView shows configuration from the shared settings store
func (m Model) renderSettingsView() string {
	title := m.styles.Title.Render("⚙️  Configuration")

	s := m.backend.Settings()

	settingsView := lipgloss.JoinVertical(
		lipgloss.Left,
		fmt.Sprintf("Download Directory: %s", s.DownloadDir),
		fmt.Sprintf("Incoming Port: %d", s.IncomingPort),
		fmt.Sprintf("Seeding Enabled: %t", s.EnableSeeding),
		fmt.Sprintf("Max Concurrent Downloads: %d", s.MaxConcurrent),
		fmt.Sprintf("Max Download Rate: %d KB/s", s.MaxDownloadRateKBps),
		fmt.Sprintf("Max Upload Rate: %d KB/s", s.MaxUploadRateKBps),
	)

	help := m.styles.Help.Render("[esc] Back")

	return lipgloss.JoinVertical(
		lipgloss.Left,
		title,
		"",
		settingsView,
		"",
		help,
	)
}

// renderInputMode renders input prompt
func (m Model) renderInputMode() string {
	title := m.styles.Title.Render(m.inputPrompt)

	input := m.textInput.View()

	help := m.styles.Help.Render("[Enter] Submit  [Esc] Cancel  [Ctrl+U] Clear  [Ctrl+V] Paste")

	// Show status message if present
	status := ""
	if m.statusMsg != "" {
		status = "\n" + m.statusStyle.Render(m.statusMsg)
	}

	return lipgloss.JoinVertical(
		lipgloss.Left,
		title,
		"",
		input,
		status,
		"",
		help,
	)
}

// handleKeyPress processes keyboard input
func (m Model) handleKeyPress(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Any key other than the confirming 'd' cancels a pending delete.
	if m.pendingDelete != "" && msg.String() != "d" {
		m.pendingDelete = ""
	}
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "a":
		// Add torrent file
		m.inputMode = true
		m.inputPrompt = "Enter .torrent file path:"
		m.textInput.SetValue("")
		m.textInput.Placeholder = "/path/to/file.torrent"
		m.textInput.Focus()
		m.statusMsg = ""
		return m, textinput.Blink

	case "m":
		// Add magnet link
		m.inputMode = true
		m.inputPrompt = "Enter magnet URI:"
		m.textInput.SetValue("")
		m.textInput.Placeholder = "magnet:?xt=urn:btih:..."
		m.textInput.Focus()
		m.statusMsg = ""
		return m, textinput.Blink

	case "enter":
		if m.currentView == viewMain && len(m.torrentKeys) > 0 && m.selectedIdx >= 0 && m.selectedIdx < len(m.torrentKeys) {
			m.currentView = viewTorrentDetails
		}
		return m, nil

	case "up", "k":
		if len(m.torrentKeys) > 0 {
			if m.selectedIdx > 0 {
				m.selectedIdx--
			} else {
				m.selectedIdx = 0
			}
			m.mainTable.SetCursor(m.selectedIdx)
		}
		return m, nil

	case "down", "j":
		if len(m.torrentKeys) > 0 {
			if m.selectedIdx < len(m.torrentKeys)-1 {
				m.selectedIdx++
			} else {
				m.selectedIdx = len(m.torrentKeys) - 1
			}
			m.mainTable.SetCursor(m.selectedIdx)
		}
		return m, nil

	case "s":
		// Start torrent
		if row, ok := m.selectedRow(); ok {
			if err := m.backend.Start(row.InfoHash); err != nil {
				m.statusMsg = "Cannot start: " + errorText(err)
				m.statusStyle = m.styles.Error
			} else {
				m.statusMsg = fmt.Sprintf("Started: %s", truncate(row.Name, 40))
				m.statusStyle = m.styles.Success
			}
			m.updateTorrentStats()
		}
		return m, nil

	case "p":
		// Pause torrent
		if row, ok := m.selectedRow(); ok {
			if err := m.backend.Stop(row.InfoHash); err != nil {
				m.statusMsg = "Cannot pause: " + errorText(err)
				m.statusStyle = m.styles.Error
			} else {
				m.statusMsg = fmt.Sprintf("Paused: %s", truncate(row.Name, 40))
				m.statusStyle = m.styles.Success
			}
			m.updateTorrentStats()
		}
		return m, nil

	case "d":
		// Delete torrent, but only after a confirming second press on the
		// same selected torrent.
		if row, ok := m.selectedRow(); ok {
			key := row.InfoHash
			if m.pendingDelete != key {
				m.pendingDelete = key
				m.statusMsg = fmt.Sprintf("Press d again to delete %q (any other key cancels)", truncate(row.Name, 40))
				m.statusStyle = m.styles.Error
				return m, nil
			}
			m.pendingDelete = ""
			torrentName := row.Name
			if err := m.backend.Delete(key, false); err != nil {
				m.statusMsg = "Error deleting torrent: " + errorText(err)
				m.statusStyle = m.styles.Error
			} else {
				m.statusMsg = fmt.Sprintf("Deleted: %s", truncate(torrentName, 40))
				m.statusStyle = m.styles.Success
			}
			// Force immediate update to refresh torrent list
			m.updateTorrentStats()
		}
		return m, nil

	case "c":
		m.currentView = viewSettings
		return m, nil

	case "esc":
		m.currentView = viewMain
		return m, nil
	}

	return m, nil
}

// selectedRow returns the row under the cursor, if any.
func (m Model) selectedRow() (downloads.Row, bool) {
	if m.selectedIdx < 0 || m.selectedIdx >= len(m.torrentKeys) {
		return downloads.Row{}, false
	}
	row, ok := m.rowByHash[m.torrentKeys[m.selectedIdx]]
	return row, ok
}

// handleInputMode processes input in input mode
func (m Model) handleInputMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		// Process input
		value := strings.TrimSpace(m.textInput.Value())

		if value == "" {
			m.statusMsg = "Input cannot be empty"
			m.statusStyle = m.styles.Error
			return m, nil
		}

		m.inputMode = false
		m.textInput.Blur()

		if strings.Contains(m.inputPrompt, "magnet") {
			// Sanitize magnet link and surface warnings about dropped trackers
			sanitized, dropped, err := engine.SanitizeMagnet(value)
			if err != nil {
				m.statusMsg = fmt.Sprintf("Invalid magnet: %v", err)
				m.statusStyle = m.styles.Error
				m.inputMode = true
				m.textInput.Focus()
				return m, textinput.Blink
			}

			if _, err := m.backend.AddMagnet(sanitized, ""); err != nil {
				m.statusMsg = "Error adding magnet: " + errorText(err)
				m.statusStyle = m.styles.Error
				m.inputMode = true
				m.textInput.Focus()
				return m, textinput.Blink
			}

			if len(dropped) > 0 {
				// show up to 3 dropped trackers in message
				display := dropped
				if len(display) > 3 {
					display = display[:3]
				}
				m.statusMsg = fmt.Sprintf("Added with warnings: dropped %d tracker(s): %s", len(dropped), strings.Join(display, ", "))
				m.statusStyle = m.styles.Error
			} else {
				m.statusMsg = "Magnet link added successfully!"
				m.statusStyle = m.styles.Success
			}

		} else if strings.Contains(m.inputPrompt, "torrent") {
			if _, err := os.Stat(value); os.IsNotExist(err) {
				m.statusMsg = fmt.Sprintf("File not found: %s", value)
				m.statusStyle = m.styles.Error
				m.inputMode = true
				m.textInput.Focus()
				return m, textinput.Blink
			}

			if _, err := m.backend.AddTorrentFile(value, ""); err != nil {
				m.statusMsg = "Error adding torrent file: " + errorText(err)
				m.statusStyle = m.styles.Error
				m.inputMode = true
				m.textInput.Focus()
				return m, textinput.Blink
			}
			m.statusMsg = "Torrent file added successfully!"
			m.statusStyle = m.styles.Success
		}

		m.updateTorrentStats()
		return m, nil

	case tea.KeyEsc:
		m.inputMode = false
		m.textInput.Blur()
		m.statusMsg = ""
		return m, nil

	case tea.KeyCtrlC:
		return m, tea.Quit
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

// buildRows renders the current torrents as table rows. It is called from
// Update (via updateTorrentStats) and from View; rows must be set during
// Update so the table's cursor/selection always matches the acted-on row.
func (m Model) buildRows() []table.Row {
	rows := make([]table.Row, 0, len(m.torrentKeys))
	for _, key := range m.torrentKeys {
		t, ok := m.rowByHash[key]
		if !ok {
			continue
		}
		name := t.Name
		if name == "" {
			name = t.InfoHash
		}
		rows = append(rows, table.Row{
			truncate(name, 40),
			fmt.Sprintf("%.1f%%", t.Percent),
			formatBytes(t.Size),
			formatBytes(int64(t.DownloadRate)) + "/s",
			t.Status,
		})
	}
	return rows
}

func (m *Model) updateTorrentStats() {
	// Preserve current selection
	var currentSelectedInfo string
	if m.selectedIdx >= 0 && m.selectedIdx < len(m.torrentKeys) {
		currentSelectedInfo = m.torrentKeys[m.selectedIdx]
	}

	rows, events := m.backend.Poll()
	m.rows = rows
	m.rowByHash = make(map[string]downloads.Row, len(rows))
	for _, r := range rows {
		m.rowByHash[r.InfoHash] = r
	}
	newKeys := make([]string, 0, len(rows))
	for _, r := range rows {
		newKeys = append(newKeys, r.InfoHash)
	}
	m.torrentKeys = newKeys

	if len(m.torrentKeys) == 0 {
		m.selectedIdx = 0
		m.selectedInfo = ""
		m.mainTable.SetCursor(0)
	} else {
		// Find the index of the previously selected torrent
		found := false
		if currentSelectedInfo != "" {
			for i, key := range m.torrentKeys {
				if key == currentSelectedInfo {
					m.selectedIdx = i
					m.selectedInfo = key
					found = true
					break
				}
			}
		}
		// If not found or no previous selection, default to first item
		if !found {
			m.selectedIdx = 0
			m.selectedInfo = m.torrentKeys[0]
		}
		m.mainTable.SetCursor(m.selectedIdx)
	}
	m.mainTable.SetRows(m.buildRows())

	// Announce finished downloads. Only the latest event is shown; the
	// desktop shell sends system notifications for the same events.
	if len(events) > 0 {
		last := events[len(events)-1]
		if last.Kind == downloads.EventCompleted {
			name := last.Name
			if name == "" {
				name = last.InfoHash
			}
			m.statusMsg = fmt.Sprintf("Download completed: %s", truncate(name, 40))
			m.statusStyle = m.styles.Success
		}
	}
}

type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// sanitizeText removes control and format characters so untrusted torrent
// names cannot move the terminal cursor, inject escape sequences or add lines.
func sanitizeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// truncate strips control characters and truncates by display width, not by
// bytes, so wide characters and multi-byte text stay intact and aligned.
func truncate(s string, max int) string {
	s = sanitizeText(s)
	if max <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= max {
		return s
	}
	if max <= 3 {
		return runewidth.Truncate(s, max, "")
	}
	return runewidth.Truncate(s, max, "...")
}

// Run starts the terminal UI on the shared downloads manager.
func Run(configPath string, version string) error {
	paths := resolvePaths(configPath)

	// Migrate a database created by older versions next to the launch
	// directory (./downloads/intunja.db) into the per-user location.
	if err := migrateLegacyDB(filepath.Join("downloads", "intunja.db"), paths.DBPath); err != nil {
		return fmt.Errorf("migrate legacy database: %w", err)
	}
	// Convert an old engine-config config.json to the shared settings format.
	if err := migrateLegacyConfig(paths.ConfigPath); err != nil {
		return fmt.Errorf("migrate config: %w", err)
	}

	mgr, err := downloads.New(downloads.Config{
		SettingsPath: paths.ConfigPath,
		DBPath:       paths.DBPath,
		TorrentDir:   paths.TorrentStoreDir,
		DownloadDir:  paths.DownloadDirectory,
	})
	if err != nil {
		return fmt.Errorf("start downloads: %s", errorText(err))
	}
	defer func() { _ = mgr.Close() }()

	model := newModel(mgr, version)
	program := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := program.Run(); err != nil {
		return fmt.Errorf("error running TUI: %w", err)
	}
	return nil
}
