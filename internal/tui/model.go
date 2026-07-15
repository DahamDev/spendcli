package tui

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"spendcli/internal/db"
	"spendcli/internal/importer"
)

type screen int

const (
	screenHome screen = iota
	screenImport
	screenTransactions
	screenCategories
	screenReports
	screenSavings
	screenForm
	screenCategoryPicker
)

type formMode int

const (
	formNone formMode = iota
	formTransaction
	formCategory
	formSavings
	formFilter
	formAccount
)

type item struct {
	title string
	desc  string
	id    int64
}

func (i item) Title() string       { return i.title }
func (i item) Description() string { return i.desc }
func (i item) FilterValue() string { return i.title + " " + i.desc }

type Model struct {
	store     *db.Store
	assetsDir string

	screen   screen
	previous screen
	menu     list.Model
	list     list.Model
	inputs   []textinput.Model
	focus    int
	form     formMode
	message  string
	err      error
	width    int
	height   int

	transactions []db.Transaction
	categories   []db.Category
	accounts     []db.Account
	filter       db.Filter
	editTx       *db.Transaction
	categoryMode string
	tableRow     int
	tableCol     int
	tableOffset  int
	editField    string
	reports      []db.ReportRow
	reportMode   string
	reportCursor int
	reportDetail string
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).Padding(0, 1)
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("63")).Padding(1, 2)
	headStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229")).Padding(0, 1)
	cellStyle  = lipgloss.NewStyle().Padding(0, 1)
	focusStyle = lipgloss.NewStyle().Background(lipgloss.Color("63")).Foreground(lipgloss.Color("230")).Padding(0, 1)
	helpStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	goodStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	badStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
)

type tableColumn struct {
	key   string
	title string
	width int
}

var transactionColumns = []tableColumn{
	{"date", "Date", 10},
	{"amount", "Amount", 10},
	{"category", "Category", 14},
	{"description", "Description", 28},
	{"payee", "Payee", 20},
	{"memo", "Memo", 18},
	{"type", "Type", 10},
	{"unique", "Unique ID", 12},
}

func New(store *db.Store, assetsDir string) Model {
	menu := newList("SpendCLI", []list.Item{
		item{"Import CSV files", "Read files copied into assets/", 0},
		item{"Transactions", "Browse, filter, add, edit, delete, categorise", 0},
		item{"Categories", "Add or delete spending categories", 0},
		item{"Reports", "Category-wise weekly, monthly, and year-to-date summaries", 0},
		item{"Savings", "Set current savings and inspect movement", 0},
	})
	m := Model{store: store, assetsDir: assetsDir, screen: screenHome, menu: menu, width: 100, height: 30}
	m.resizeLists()
	m.refreshAll()
	return m
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = size.Width
		m.height = size.Height
		m.resizeLists()
		m.keepTableSelectionVisible()
		return m, nil
	}

	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "q":
			if m.screen != screenForm {
				return m, tea.Quit
			}
		case "esc":
			if m.screen != screenHome {
				if m.screen == screenReports && m.reportDetail != "" {
					m.reportDetail = ""
					m.openReports(m.reportMode)
					return m, nil
				}
				m.back()
				m.message = ""
				m.err = nil
				return m, nil
			}
		}
	}

	switch m.screen {
	case screenHome:
		return m.updateHome(msg)
	case screenImport:
		return m.updateImport(msg)
	case screenTransactions:
		return m.updateTransactions(msg)
	case screenCategories:
		return m.updateCategories(msg)
	case screenReports:
		return m.updateReports(msg)
	case screenSavings:
		return m.updateSavings(msg)
	case screenForm:
		return m.updateForm(msg)
	case screenCategoryPicker:
		return m.updateCategoryPicker(msg)
	default:
		return m, nil
	}
}

func (m *Model) back() {
	switch m.screen {
	case screenForm, screenCategoryPicker:
		switch m.previous {
		case screenTransactions:
			m.openTransactions()
		case screenCategories:
			m.openCategories()
		case screenSavings:
			m.screen = screenSavings
		default:
			m.screen = screenHome
		}
	default:
		m.screen = screenHome
	}
}

func (m Model) View() string {
	var body string
	switch m.screen {
	case screenHome:
		body = m.menu.View()
	case screenImport, screenCategories, screenCategoryPicker:
		body = m.list.View()
	case screenTransactions:
		body = m.transactionsView()
	case screenReports:
		body = m.reportView()
	case screenSavings:
		body = m.savingsView()
	case screenForm:
		body = m.formView()
	}
	status := ""
	if m.message != "" {
		status = "\n" + goodStyle.Render(m.message)
	}
	if m.err != nil {
		status = "\n" + badStyle.Render(m.err.Error())
	}
	contentWidth := m.contentWidth()
	if contentWidth > 0 {
		body = lipgloss.NewStyle().Width(contentWidth).Render(body)
	}
	return titleStyle.Render("spendcli") + "\n" + boxStyle.Width(contentWidth+4).Render(body) + status + "\n" + helpStyle.Width(m.width).Render(m.helpText())
}

func (m Model) helpText() string {
	switch m.screen {
	case screenHome:
		return "up/down move | enter open | q quit"
	case screenImport:
		return "up/down choose file | enter import | esc home | q quit"
	case screenTransactions:
		return "arrows/hjkl move cells | enter/e edit cell | category cell opens dropdown | n add transaction | d delete | / filter | x clear filter | esc home | q quit"
	case screenCategories:
		return "up/down choose category | n add new category | d delete category | esc home | q quit"
	case screenCategoryPicker:
		if m.categoryMode == "filter" {
			return "up/down choose filter category | enter continue filter | esc cancel | q quit"
		}
		return "up/down choose category | enter apply category | esc cancel | q quit"
	case screenReports:
		if m.reportDetail != "" {
			return "up/down scan categories | b back to periods | 1 weekly | 2 monthly | 3 year-to-date | esc periods | q quit"
		}
		return "1 weekly periods | 2 monthly periods | 3 year-to-date by category | up/down choose period | enter view category detail | esc home | q quit"
	case screenSavings:
		return "n add account | transfer categories update account balances | esc home | q quit"
	case screenForm:
		return "type value | tab/down next field | shift+tab/up previous field | enter save | esc cancel"
	default:
		return "esc back | q quit"
	}
}

func (m Model) updateHome(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.menu, cmd = m.menu.Update(msg)
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" {
		switch m.menu.Index() {
		case 0:
			m.openImport()
		case 1:
			m.openTransactions()
		case 2:
			m.openCategories()
		case 3:
			m.openReports("monthly")
		case 4:
			m.screen = screenSavings
		}
	}
	return m, cmd
}

func (m *Model) openImport() {
	files, err := importer.CSVFiles(m.assetsDir)
	if err != nil {
		m.err = err
		return
	}
	var items []list.Item
	for _, file := range files {
		items = append(items, item{filepath.Base(file), file, 0})
	}
	m.list = newList("Import CSV", items)
	m.resizeLists()
	m.screen = screenImport
}

func (m Model) updateImport(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" {
		selected, ok := m.list.SelectedItem().(item)
		if !ok {
			return m, cmd
		}
		result, err := importer.ImportFile(m.store, selected.desc)
		if err != nil {
			m.err = err
			return m, cmd
		}
		m.message = fmt.Sprintf("%s: imported %d, skipped duplicates %d, failed %d", result.File, result.Imported, result.Duplicate, result.Failed)
		m.refreshAll()
	}
	return m, cmd
}

func (m *Model) openTransactions() {
	m.refreshTransactions()
	if m.tableRow >= len(m.transactions) {
		m.tableRow = len(m.transactions) - 1
	}
	if m.tableRow < 0 {
		m.tableRow = 0
	}
	if m.tableCol >= len(transactionColumns) {
		m.tableCol = len(transactionColumns) - 1
	}
	m.keepTableSelectionVisible()
	m.screen = screenTransactions
}

func (m Model) updateTransactions(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "up", "k":
			m.moveTableRow(-1)
		case "down", "j":
			m.moveTableRow(1)
		case "left", "h":
			if m.tableCol > 0 {
				m.tableCol--
			}
		case "right", "l", "tab":
			if m.tableCol < len(transactionColumns)-1 {
				m.tableCol++
			}
		case "n":
			m.startTransactionForm(nil)
		case "e", "enter":
			if tx := m.selectedTransaction(); tx != nil {
				m.startCellEdit(tx)
			}
		case "d":
			if tx := m.selectedTransaction(); tx != nil {
				if err := m.store.DeleteTransaction(tx.ID); err != nil {
					m.err = err
				} else {
					m.message = "transaction deleted"
					m.openTransactions()
				}
			}
		case "c":
			if tx := m.selectedTransaction(); tx != nil {
				m.editTx = tx
				m.openTransactionCategoryPicker()
			}
		case "/":
			m.openFilterCategoryPicker()
		case "x":
			m.filter = db.Filter{}
			m.message = "filter cleared"
			m.openTransactions()
		}
	}
	return m, nil
}

func (m *Model) openCategories() {
	m.refreshCategories()
	items := make([]list.Item, 0, len(m.categories))
	for _, c := range m.categories {
		desc := fmt.Sprintf("id %d", c.ID)
		if c.TransferType.Valid && c.AccountName.Valid {
			desc = fmt.Sprintf("transfer %s -> %s", c.TransferType.String, c.AccountName.String)
		}
		items = append(items, item{c.Name, desc, c.ID})
	}
	m.list = newList("Categories", items)
	m.resizeLists()
	m.screen = screenCategories
}

func (m Model) updateCategories(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "n":
			m.startCategoryForm()
		case "d":
			if selected, ok := m.list.SelectedItem().(item); ok {
				if err := m.store.DeleteCategory(selected.id); err != nil {
					m.err = err
				} else {
					m.message = "category deleted; matching transactions are now uncategorised"
					m.openCategories()
				}
			}
		}
	}
	return m, cmd
}

func (m *Model) openTransactionCategoryPicker() {
	m.refreshCategories()
	items := []list.Item{item{"Uncategorised", "clear category", 0}}
	for _, c := range m.categories {
		items = append(items, item{c.Name, categoryDescription(c), c.ID})
	}
	m.list = newList("Choose Category", items)
	m.resizeLists()
	m.categoryMode = "transaction"
	m.previous = screenTransactions
	m.screen = screenCategoryPicker
}

func (m *Model) openFilterCategoryPicker() {
	m.refreshCategories()
	items := []list.Item{item{"All categories", "no category filter", 0}}
	for _, c := range m.categories {
		items = append(items, item{c.Name, categoryDescription(c), c.ID})
	}
	m.list = newList("Filter Category", items)
	m.resizeLists()
	m.categoryMode = "filter"
	m.previous = screenTransactions
	m.screen = screenCategoryPicker
}

func categoryDescription(c db.Category) string {
	if c.TransferType.Valid && c.AccountName.Valid {
		return fmt.Sprintf("account transfer %s -> %s", c.TransferType.String, c.AccountName.String)
	}
	return ""
}

func (m Model) updateCategoryPicker(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" && m.categoryMode == "filter" {
		selected, ok := m.list.SelectedItem().(item)
		if !ok {
			return m, cmd
		}
		m.filter.CategoryID = selected.id
		m.message = "category filter: " + selected.title
		m.startFilterForm()
		return m, cmd
	}
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" && m.editTx != nil {
		tx := *m.editTx
		selected, ok := m.list.SelectedItem().(item)
		if !ok {
			return m, cmd
		}
		if selected.id == 0 {
			tx.CategoryID = sql.NullInt64{}
		} else {
			tx.CategoryID = sql.NullInt64{Int64: selected.id, Valid: true}
		}
		if err := m.store.UpdateTransaction(tx); err != nil {
			m.err = err
		} else {
			m.message = "transaction category updated"
			m.openTransactions()
		}
	}
	return m, cmd
}

func (m *Model) openReports(mode string) {
	var err error
	m.reportMode = mode
	m.reportDetail = ""
	switch mode {
	case "week":
		m.reports, err = m.store.ReportWeeklyPeriods()
	case "ytd":
		m.reports, err = m.store.ReportYearToDateByCategory()
	default:
		m.reportMode = "monthly"
		m.reports, err = m.store.ReportMonthlyPeriods()
	}
	m.clampReportCursor()
	m.err = err
	m.screen = screenReports
}

func (m Model) updateReports(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "up", "k":
			if m.reportCursor > 0 {
				m.reportCursor--
			}
		case "down", "j":
			if m.reportCursor < len(m.reports)-1 {
				m.reportCursor++
			}
		case "enter":
			if m.reportDetail == "" && m.reportMode != "ytd" && len(m.reports) > 0 {
				m.openReportDetail(m.reports[m.reportCursor].Period)
			}
		case "b":
			if m.reportDetail != "" {
				m.openReports(m.reportMode)
			}
		case "1":
			m.openReports("week")
		case "2":
			m.openReports("monthly")
		case "3":
			m.openReports("ytd")
		}
	}
	return m, nil
}

func (m *Model) openReportDetail(period string) {
	var err error
	m.reportDetail = period
	switch m.reportMode {
	case "week":
		m.reports, err = m.store.ReportWeeklyCategoryDetail(period)
	default:
		m.reports, err = m.store.ReportMonthlyCategoryDetail(period)
	}
	m.reportCursor = 0
	m.err = err
}

func (m *Model) clampReportCursor() {
	if len(m.reports) == 0 {
		m.reportCursor = 0
		return
	}
	if m.reportCursor >= len(m.reports) {
		m.reportCursor = len(m.reports) - 1
	}
	if m.reportCursor < 0 {
		m.reportCursor = 0
	}
}

func (m Model) updateSavings(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "n":
			m.startAccountForm()
		}
	}
	return m, nil
}

func (m *Model) startTransactionForm(tx *db.Transaction) {
	m.form = formTransaction
	m.editTx = tx
	m.editField = ""
	labels := []string{"Date YYYY-MM-DD", "Unique ID", "Description", "Amount", "Type", "Payee", "Memo"}
	values := []string{time.Now().Format("2006-01-02"), "", "", "0.00", "MANUAL", "", ""}
	if tx != nil {
		values = []string{tx.Date.Format("2006-01-02"), tx.UniqueID, tx.Description, fmt.Sprintf("%.2f", tx.Amount), tx.TranType, tx.Payee, tx.Memo}
	}
	m.inputs = makeInputs(labels, values)
	m.resizeLists()
	m.focus = 0
	m.previous = screenTransactions
	m.screen = screenForm
}

func (m *Model) startCellEdit(tx *db.Transaction) {
	column := transactionColumns[m.tableCol]
	m.editTx = tx
	m.editField = column.key
	if column.key == "category" {
		m.openTransactionCategoryPicker()
		return
	}
	m.form = formTransaction
	m.inputs = makeInputs([]string{column.title}, []string{m.cellValue(*tx, column.key)})
	m.resizeLists()
	m.focus = 0
	m.previous = screenTransactions
	m.screen = screenForm
}

func (m *Model) startCategoryForm() {
	m.form = formCategory
	m.inputs = makeInputs([]string{"Category name", "Transfer direction (blank/in/out)", "Account name (for transfer)"}, []string{"", "", ""})
	m.resizeLists()
	m.focus = 0
	m.previous = screenCategories
	m.screen = screenForm
}

func (m *Model) startAccountForm() {
	m.form = formAccount
	m.inputs = makeInputs([]string{"Account name", "Current amount"}, []string{"", "0.00"})
	m.resizeLists()
	m.focus = 0
	m.previous = screenSavings
	m.screen = screenForm
}

func (m *Model) startSavingsForm() {
	current, _ := m.store.CurrentSavings()
	m.form = formSavings
	m.inputs = makeInputs([]string{"Current savings amount"}, []string{fmt.Sprintf("%.2f", current)})
	m.resizeLists()
	m.focus = 0
	m.previous = screenSavings
	m.screen = screenForm
}

func (m *Model) startFilterForm() {
	m.form = formFilter
	m.inputs = makeInputs([]string{"Keyword", "From YYYY-MM-DD", "To YYYY-MM-DD"}, []string{m.filter.Keyword, formatDateInput(m.filter.From), formatDateInput(m.filter.To)})
	m.resizeLists()
	m.focus = 0
	m.previous = screenTransactions
	m.screen = screenForm
}

func (m Model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "tab", "down":
			m.focus = (m.focus + 1) % len(m.inputs)
		case "shift+tab", "up":
			m.focus--
			if m.focus < 0 {
				m.focus = len(m.inputs) - 1
			}
		case "enter":
			if err := m.submitForm(); err != nil {
				m.err = err
			}
			return m, nil
		}
	}
	cmds := make([]tea.Cmd, len(m.inputs))
	for i := range m.inputs {
		if i == m.focus {
			m.inputs[i].Focus()
		} else {
			m.inputs[i].Blur()
		}
		m.inputs[i], cmds[i] = m.inputs[i].Update(msg)
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) submitForm() error {
	m.err = nil
	switch m.form {
	case formTransaction:
		if m.editField != "" {
			if err := m.applyCellEdit(); err != nil {
				return err
			}
			m.message = "cell updated"
			m.openTransactions()
			return nil
		}
		tx, err := m.transactionFromInputs()
		if err != nil {
			return err
		}
		if m.editTx != nil {
			tx.ID = m.editTx.ID
			tx.CategoryID = m.editTx.CategoryID
			if err := m.store.UpdateTransaction(tx); err != nil {
				return err
			}
			m.message = "transaction updated"
		} else {
			inserted, err := m.store.InsertTransaction(tx)
			if err != nil {
				return err
			}
			if inserted {
				m.message = "transaction added"
			} else {
				m.message = "duplicate transaction ignored"
			}
		}
		m.openTransactions()
	case formCategory:
		if err := m.store.AddCategoryWithTransfer(m.inputs[0].Value(), m.inputs[1].Value(), m.inputs[2].Value()); err != nil {
			return err
		}
		m.message = "category added"
		m.openCategories()
	case formAccount:
		amount, err := strconv.ParseFloat(strings.TrimSpace(m.inputs[1].Value()), 64)
		if err != nil {
			return err
		}
		if err := m.store.AddAccount(m.inputs[0].Value(), amount); err != nil {
			return err
		}
		m.message = "account added"
		m.screen = screenSavings
	case formSavings:
		amount, err := strconv.ParseFloat(strings.TrimSpace(m.inputs[0].Value()), 64)
		if err != nil {
			return err
		}
		if err := m.store.SetCurrentSavings(amount); err != nil {
			return err
		}
		m.message = "current savings updated"
		m.screen = screenSavings
	case formFilter:
		filter, err := m.filterFromInputs()
		if err != nil {
			return err
		}
		m.filter = filter
		m.message = "filter applied"
		m.openTransactions()
	}
	return nil
}

func (m *Model) applyCellEdit() error {
	if m.editTx == nil {
		return fmt.Errorf("no transaction selected")
	}
	tx := *m.editTx
	value := strings.TrimSpace(m.inputs[0].Value())
	switch m.editField {
	case "date":
		date, err := time.Parse("2006-01-02", value)
		if err != nil {
			return err
		}
		tx.Date = date
	case "amount":
		amount, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return err
		}
		tx.Amount = amount
	case "description":
		if value == "" {
			return fmt.Errorf("description is required")
		}
		tx.Description = value
	case "payee":
		tx.Payee = value
	case "memo":
		tx.Memo = value
	case "type":
		tx.TranType = value
	case "unique":
		if value == "" {
			return fmt.Errorf("unique id is required")
		}
		tx.UniqueID = value
	default:
		return fmt.Errorf("field %q is not editable here", m.editField)
	}
	return m.store.UpdateTransaction(tx)
}

func (m Model) transactionFromInputs() (db.Transaction, error) {
	date, err := time.Parse("2006-01-02", strings.TrimSpace(m.inputs[0].Value()))
	if err != nil {
		return db.Transaction{}, err
	}
	amount, err := strconv.ParseFloat(strings.TrimSpace(m.inputs[3].Value()), 64)
	if err != nil {
		return db.Transaction{}, err
	}
	desc := strings.TrimSpace(m.inputs[2].Value())
	if desc == "" {
		return db.Transaction{}, fmt.Errorf("description is required")
	}
	uniqueID := strings.TrimSpace(m.inputs[1].Value())
	if uniqueID == "" {
		uniqueID = fmt.Sprintf("manual-%d", time.Now().UnixNano())
	}
	return db.Transaction{
		Date:        date,
		UniqueID:    uniqueID,
		Description: desc,
		Amount:      amount,
		TranType:    strings.TrimSpace(m.inputs[4].Value()),
		Payee:       strings.TrimSpace(m.inputs[5].Value()),
		Memo:        strings.TrimSpace(m.inputs[6].Value()),
	}, nil
}

func (m Model) filterFromInputs() (db.Filter, error) {
	f := m.filter
	f.Keyword = strings.TrimSpace(m.inputs[0].Value())
	f.From = nil
	f.To = nil
	if v := strings.TrimSpace(m.inputs[1].Value()); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return f, err
		}
		f.From = &t
	}
	if v := strings.TrimSpace(m.inputs[2].Value()); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return f, err
		}
		f.To = &t
	}
	return f, nil
}

func formatDateInput(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.Format("2006-01-02")
}

func (m Model) selectedTransaction() *db.Transaction {
	if m.tableRow < 0 || m.tableRow >= len(m.transactions) {
		return nil
	}
	tx := m.transactions[m.tableRow]
	return &tx
}

func (m *Model) moveTableRow(delta int) {
	if len(m.transactions) == 0 {
		m.tableRow = 0
		m.tableOffset = 0
		return
	}
	m.tableRow += delta
	if m.tableRow < 0 {
		m.tableRow = 0
	}
	if m.tableRow >= len(m.transactions) {
		m.tableRow = len(m.transactions) - 1
	}
	visibleRows := m.visibleTableRows()
	if m.tableRow < m.tableOffset {
		m.tableOffset = m.tableRow
	}
	if m.tableRow >= m.tableOffset+visibleRows {
		m.tableOffset = m.tableRow - visibleRows + 1
	}
}

func (m *Model) keepTableSelectionVisible() {
	if len(m.transactions) == 0 {
		m.tableOffset = 0
		return
	}
	visibleRows := m.visibleTableRows()
	if m.tableOffset > m.tableRow {
		m.tableOffset = m.tableRow
	}
	if m.tableRow >= m.tableOffset+visibleRows {
		m.tableOffset = m.tableRow - visibleRows + 1
	}
	maxOffset := len(m.transactions) - visibleRows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.tableOffset > maxOffset {
		m.tableOffset = maxOffset
	}
	if m.tableOffset < 0 {
		m.tableOffset = 0
	}
}

func (m *Model) refreshAll() {
	m.refreshCategories()
	m.refreshTransactions()
	m.refreshAccounts()
}

func (m *Model) refreshCategories() {
	categories, err := m.store.Categories()
	m.categories = categories
	m.err = err
}

func (m *Model) refreshTransactions() {
	transactions, err := m.store.Transactions(m.filter, 500)
	m.transactions = transactions
	m.err = err
}

func (m *Model) refreshAccounts() {
	accounts, err := m.store.Accounts()
	m.accounts = accounts
	m.err = err
}

func (m Model) reportView() string {
	var b strings.Builder
	categoryWidth := m.reportCategoryWidth()
	periodWidth := m.reportPeriodWidth()
	if m.reportDetail != "" {
		b.WriteString(fmt.Sprintf("%s category detail: %s\n\n", reportTitle(m.reportMode), m.reportDetail))
		b.WriteString(reportTotals(m.reports))
		b.WriteByte('\n')
		b.WriteString(categoryBreakdown(m.reports, categoryWidth, m.reportCursor))
	} else if m.reportMode == "ytd" {
		b.WriteString("Year-to-date category report\n\n")
		b.WriteString(reportTotals(m.reports))
		b.WriteByte('\n')
		b.WriteString(categoryBreakdown(m.reports, categoryWidth, m.reportCursor))
	} else {
		b.WriteString(fmt.Sprintf("%s periods\n\n", reportTitle(m.reportMode)))
		b.WriteString(fmt.Sprintf("%-*s %12s %12s %12s\n", periodWidth, "Period", "Income", "Spend", "Net"))
		for i, row := range m.reports {
			line := fmt.Sprintf("%-*s %12.2f %12.2f %12.2f", periodWidth, truncate(row.Period, periodWidth), row.Income, row.Spend, row.Net)
			if i == m.reportCursor {
				b.WriteString(focusStyle.Render(line))
			} else {
				b.WriteString(line)
			}
			b.WriteByte('\n')
		}
	}
	if len(m.reports) == 0 {
		b.WriteString("No transactions yet.\n")
	}
	return b.String()
}

func categoryBreakdown(rows []db.ReportRow, categoryWidth, cursor int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%-*s %12s\n", categoryWidth, "Income category", "Income"))
	hasIncome := false
	for i, row := range rows {
		if row.Income <= 0 {
			continue
		}
		hasIncome = true
		line := fmt.Sprintf("%-*s %12.2f", categoryWidth, truncate(row.Category, categoryWidth), row.Income)
		if i == cursor {
			b.WriteString(focusStyle.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteByte('\n')
	}
	if !hasIncome {
		b.WriteString("No income categories.\n")
	}
	b.WriteByte('\n')
	b.WriteString(fmt.Sprintf("%-*s %12s\n", categoryWidth, "Spend category", "Spend"))
	hasSpend := false
	for i, row := range rows {
		if row.Spend <= 0 {
			continue
		}
		hasSpend = true
		line := fmt.Sprintf("%-*s %12.2f", categoryWidth, truncate(row.Category, categoryWidth), row.Spend)
		if i == cursor {
			b.WriteString(focusStyle.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteByte('\n')
	}
	if !hasSpend {
		b.WriteString("No spend categories.\n")
	}
	return b.String()
}

func reportTotals(rows []db.ReportRow) string {
	var income, spend, net float64
	for _, row := range rows {
		income += row.Income
		spend += row.Spend
		net += row.Net
	}
	return fmt.Sprintf("Overall income: %.2f | Overall spend: %.2f | Net: %.2f\n", income, spend, net)
}

func reportTitle(mode string) string {
	switch mode {
	case "week":
		return "Weekly"
	case "monthly":
		return "Monthly"
	case "ytd":
		return "Year-to-date"
	default:
		return "Report"
	}
}

func (m Model) transactionsView() string {
	var b strings.Builder
	b.WriteString("Transactions spreadsheet\n")
	b.WriteByte('\n')

	columns := m.responsiveColumns()
	for _, col := range columns {
		b.WriteString(headStyle.Render(padCell(col.title, col.width)))
	}
	b.WriteByte('\n')

	if len(m.transactions) == 0 {
		b.WriteString("\nNo transactions. Import a CSV or press n to add one.\n")
		return b.String()
	}

	visibleRows := m.visibleTableRows()
	end := m.tableOffset + visibleRows
	if end > len(m.transactions) {
		end = len(m.transactions)
	}
	for row := m.tableOffset; row < end; row++ {
		tx := m.transactions[row]
		for colIdx, col := range columns {
			value := padCell(m.cellValue(tx, col.key), col.width)
			style := cellStyle
			if row == m.tableRow && colIdx == m.tableCol {
				style = focusStyle
			}
			b.WriteString(style.Render(value))
		}
		b.WriteByte('\n')
	}
	b.WriteString(fmt.Sprintf("\nRow %d of %d | Column: %s", m.tableRow+1, len(m.transactions), transactionColumns[m.tableCol].title))
	if m.filter.Keyword != "" || m.filter.CategoryID != 0 || m.filter.From != nil || m.filter.To != nil {
		b.WriteString(" | filter active")
	}
	return b.String()
}

func (m *Model) resizeLists() {
	width := m.contentWidth()
	height := m.contentHeight()
	if width < 20 {
		width = 20
	}
	if height < 8 {
		height = 8
	}
	if m.menu.Title != "" {
		m.menu.SetSize(width, height)
	}
	if m.list.Title != "" {
		m.list.SetSize(width, height)
	}
	for i := range m.inputs {
		m.inputs[i].Width = m.inputWidth()
	}
}

func (m Model) contentWidth() int {
	width := m.width - 8
	if m.width > 0 && width < 40 {
		narrow := m.width - 4
		if narrow < 20 {
			return 20
		}
		return narrow
	}
	if width < 40 {
		return 40
	}
	return width
}

func (m Model) contentHeight() int {
	height := m.height - 8
	if height < 8 {
		return 8
	}
	return height
}

func (m Model) visibleTableRows() int {
	rows := m.contentHeight() - 6
	if rows < 5 {
		return 5
	}
	return rows
}

func (m Model) inputWidth() int {
	width := m.contentWidth() - 24
	if width < 24 {
		return 24
	}
	if width > 80 {
		return 80
	}
	return width
}

func (m Model) reportCategoryWidth() int {
	width := m.contentWidth() - 42
	if width < 12 {
		return 12
	}
	return width
}

func (m Model) reportPeriodWidth() int {
	width := m.contentWidth() - 42
	if width < 10 {
		return 10
	}
	if width > 24 {
		return 24
	}
	return width
}

func (m Model) responsiveColumns() []tableColumn {
	columns := make([]tableColumn, len(transactionColumns))
	copy(columns, transactionColumns)
	total := 0
	for _, col := range columns {
		total += col.width + 2
	}
	available := m.contentWidth()
	if available >= total {
		extra := available - total
		columns[3].width += extra / 2
		columns[4].width += extra / 4
		columns[5].width += extra - extra/2 - extra/4
		return columns
	}
	deficit := total - available
	shrinkOrder := []int{3, 4, 5, 2, 7, 6}
	minWidths := map[int]int{2: 10, 3: 14, 4: 12, 5: 10, 6: 6, 7: 8}
	for deficit > 0 {
		changed := false
		for _, idx := range shrinkOrder {
			min := minWidths[idx]
			if columns[idx].width > min {
				columns[idx].width--
				deficit--
				changed = true
				if deficit == 0 {
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	return columns
}

func (m Model) cellValue(tx db.Transaction, key string) string {
	switch key {
	case "date":
		return tx.Date.Format("2006-01-02")
	case "amount":
		return fmt.Sprintf("%.2f", tx.Amount)
	case "category":
		if tx.Category.Valid {
			return tx.Category.String
		}
		return "Uncategorised"
	case "description":
		return tx.Description
	case "payee":
		return tx.Payee
	case "memo":
		return tx.Memo
	case "type":
		return tx.TranType
	case "unique":
		return tx.UniqueID
	default:
		return ""
	}
}

func padCell(value string, width int) string {
	value = truncate(value, width)
	return fmt.Sprintf("%-*s", width, value)
}

func truncate(value string, width int) string {
	value = strings.ReplaceAll(value, "\n", " ")
	runes := []rune(value)
	if len(runes) > width {
		if width <= 1 {
			return string(runes[:width])
		}
		value = string(runes[:width-1]) + "~"
	} else {
		value = string(runes)
	}
	return value
}

func (m Model) savingsView() string {
	accounts, err := m.store.Accounts()
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	b.WriteString("Accounts\n\n")
	b.WriteString(fmt.Sprintf("%-24s %12s %12s %12s %12s\n", "Account", "Current", "In", "Out", "Projected"))
	for _, account := range accounts {
		b.WriteString(fmt.Sprintf("%-24s %12.2f %12.2f %12.2f %12.2f\n", truncate(account.Name, 24), account.Current, account.In, account.Out, account.Balance))
	}
	if len(accounts) == 0 {
		b.WriteString("No accounts yet. Press n to add one.\n")
	}
	b.WriteString("\nCreate transfer categories from Categories with direction in/out and account name.")
	return b.String()
}

func (m Model) formView() string {
	var b strings.Builder
	for i := range m.inputs {
		b.WriteString(m.inputs[i].View())
		b.WriteByte('\n')
	}
	b.WriteString("\nenter submit | tab next")
	return b.String()
}

func newList(title string, items []list.Item) list.Model {
	l := list.New(items, list.NewDefaultDelegate(), 1, 1)
	l.Title = title
	l.SetShowStatusBar(true)
	l.SetFilteringEnabled(true)
	l.Styles.Title = titleStyle
	return l
}

func makeInputs(placeholders, values []string) []textinput.Model {
	inputs := make([]textinput.Model, len(placeholders))
	for i := range placeholders {
		input := textinput.New()
		input.Placeholder = placeholders[i]
		input.Prompt = placeholders[i] + ": "
		input.SetValue(values[i])
		input.CharLimit = 160
		input.Width = 24
		if i == 0 {
			input.Focus()
		}
		inputs[i] = input
	}
	return inputs
}
