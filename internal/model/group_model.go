package model

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"go.fuzzyporpoise.dev/book/internal/theme"
	"go.fuzzyporpoise.dev/book/pkg/book"
	"go.fuzzyporpoise.dev/book/pkg/catalog"
	"go.fuzzyporpoise.dev/book/pkg/web"
)

type groupModel struct {
	book   *Book
	config *theme.UIConfig
	// groups is the sorted list of group names known at construction time.
	groups []string
	// members is the sorted list of mark titles in the selected group.
	members []string
	// memberIDs maps a mark title to its catalog ID for the selected group.
	memberIDs map[string]string
	// selectedGroup is the group chosen in the form.
	selectedGroup string
	// selectedMark is the mark title chosen in the form.
	selectedMark string
}

type getGroupModel struct {
	get    groupModel
	action string
}

func (m getGroupModel) Init() tea.Cmd {
	return m.get.book.form.Init()
}

// reloadFromForm syncs derived state from the form selections. The group list
// is static for the screen's lifetime; the member list is recomputed from the
// index-backed group membership carried on the model.
func (m getGroupModel) reloadFromForm() getGroupModel {
	m.get.selectedGroup = m.get.book.form.GetString("group")
	m.get.selectedMark = m.get.book.form.GetString("mark")
	return m
}

func (m getGroupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.get.book.width = min(msg.Width, maxWidth) - m.get.book.styles.Base.GetHorizontalFrameSize()
	case tea.KeyPressMsg:
		if cmd, handled := handleCommonKeys(m.get.book.form, msg); handled {
			return m, cmd
		}
	case errMsg:
		m.get.book.err = msg
		return m, tea.Quit
	}

	var cmds []tea.Cmd

	form, cmd := m.get.book.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.get.book.form = f
		cmds = append(cmds, cmd)
	}

	if m.get.book.form.State != huh.StateCompleted {
		m = m.reloadFromForm()
	}

	if m.get.book.form.State == huh.StateCompleted {
		m = m.reloadFromForm()
		switch m.action {
		case "list":
			cmds = append(cmds, tea.Quit)
		case "open":
			urls := m.get.memberURLs(m.get.selectedGroup)
			cmd = func() tea.Msg {
				if err := web.OpenURLs(urls); err != nil {
					return errMsg{err}
				}
				return nil
			}
			cmds = append(cmds, cmd, tea.Quit)
		case "add", "rm":
			cmds = append(cmds, m.get.updateGroupCmd(m.action))
		}
	}

	return m, tea.Batch(cmds...)
}

// memberURLs returns the URLs of the selected group's members, resolved from
// the loaded shelves so the TUI stays on the same read path as the CLI.
func (m groupModel) memberURLs(group string) []string {
	if m.book.shelves == nil {
		return nil
	}
	var urls []string
	for _, shelf := range *m.book.shelves {
		for _, col := range shelf.Collections {
			for _, mark := range col.Marks {
				if mark.IsDeleted() {
					continue
				}
				if slices.Contains(mark.Tags, book.TabGroupTag(group)) {
					urls = append(urls, mark.URL)
				}
			}
		}
	}
	return urls
}

// updateGroupCmd mutates only the group tag on the selected mark and persists
// the shelf. It never replaces the whole tag slice, so ordinary tags and other
// group memberships survive.
func (m groupModel) updateGroupCmd(action string) tea.Cmd {
	return func() tea.Msg {
		id := m.memberIDs[m.selectedMark]
		if id == "" {
			return errMsg{fmt.Errorf("mark %q not found", m.selectedMark)}
		}
		target := m.book.shelves.FindMarkByID(id)
		if target == nil {
			return errMsg{fmt.Errorf("mark with id %q not found", id)}
		}
		switch action {
		case "add":
			target.Tags = book.AddTabGroup(target.Tags, m.selectedGroup)
		case "rm":
			target.Tags = book.RemoveTabGroup(target.Tags, m.selectedGroup)
		}
		target.Touch()
		if err := catalog.UpdateShelfFile(target.Shelf); err != nil {
			return errMsg{err}
		}
		return shelfSavedMsg{}
	}
}

func (m getGroupModel) View() tea.View {
	if m.get.book.form.State == huh.StateCompleted || m.get.book.width <= 0 {
		return altScreenView("")
	}

	s := m.get.book.styles

	v := strings.TrimSuffix(m.get.book.form.View(), "\n\n")
	form := s.Form.Render(v)

	var status string
	{
		displayGroup := m.get.book.form.GetString("group")
		currentGroup := lipglossDimmer(s.StatusHeader, "Picked Group", displayGroup)
		status = m.get.book.statusPanel(form, currentGroup, 14)
	}

	errors := m.get.book.form.Errors()
	header := m.get.book.appBoundaryView("book tab group system")
	if len(errors) > 0 {
		header = m.get.book.appErrorBoundaryView(m.get.book.errorView())
	}
	body := lipgloss.JoinHorizontal(lipgloss.Left, form, status)

	footer := m.get.book.appBoundaryView(m.get.book.form.Help().ShortHelpView(m.get.book.form.KeyBinds()))
	if len(errors) > 0 {
		footer = m.get.book.appErrorBoundaryView("")
	}
	return altScreenView(s.Base.Render(header + "\n" + body + "\n\n" + footer))
}

// SkipProgram implements NonInteractive. The list action hides every form
// group, so the screen has nothing to ask.
func (m getGroupModel) SkipProgram() bool {
	return m.action == "list"
}

// ResultView returns the completion output for the caller to print after the
// program exits.
func (m getGroupModel) ResultView() string {
	if m.get.book.form.State != huh.StateCompleted || m.get.book.err != nil {
		return ""
	}
	switch m.action {
	case "list":
		return renderCompletedView(m.get.book.styles, m.get.book.tmpls, "group-list", viewData{
			List: m.get.groups,
		}).Content
	case "open":
		return renderCompletedView(m.get.book.styles, m.get.book.tmpls, "group-open", viewData{
			Primary: m.get.selectedGroup,
			List:    m.get.memberURLs(m.get.selectedGroup),
		}).Content
	case "add", "rm":
		return renderCompletedView(m.get.book.styles, m.get.book.tmpls, "group-membership", viewData{
			Primary:   m.get.selectedGroup,
			Secondary: m.get.selectedMark,
		}).Content
	}
	return ""
}

// Error returns the terminal error, if any, for the caller to surface after
// the program exits.
func (m getGroupModel) Error() error {
	return m.get.book.err
}

// GetGroupForm builds the TUI model for listing, opening, and editing tab
// group membership. Group names come from the loaded shelves' tags; the member
// list for a group is resolved from the same in-memory catalog.
func GetGroupForm(bs *book.BookShelves, config *theme.UIConfig, action string) getGroupModel {
	m := groupModel{book: &Book{width: 0}}
	m.book.styles = NewStyles(config)
	m.book.tmpls = config.Templates
	m.book.shelves = bs
	m.config = config
	m.groups = shelfTabGroups(bs)
	m.memberIDs = map[string]string{}

	var (
		chosenGroup string
		chosenMark  string
		agree       = true
	)

	m.book.form = huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Pick your group.").
				Options(huh.NewOptions(m.groups...)...).
				Key("group").
				Value(&chosenGroup),
		).WithHideFunc(func() bool {
			return action == "list"
		}),

		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Pick your mark.").
				OptionsFunc(func() []huh.Option[string] {
					titles, ids := groupMembers(bs, chosenGroup)
					m.memberIDs = ids
					return huh.NewOptions(titles...)
				}, &chosenGroup).
				Key("mark").
				Value(&chosenMark).
				Height(19),
		).WithHideFunc(func() bool {
			return action != "add" && action != "rm"
		}),

		huh.NewGroup(
			huh.NewConfirm().
				Key("done").
				Title("All done picked?").
				Description("shift+tab to go back.").
				Validate(func(v bool) error {
					if !v {
						return fmt.Errorf("welp, finish up then")
					}
					return nil
				}).
				Value(&agree).
				Affirmative("Yep").
				Negative("Wait, no"),
		).WithHideFunc(func() bool {
			return action == "list"
		}),
	).
		WithWidth(45).
		WithShowHelp(false).
		WithShowErrors(false).
		WithTheme(config.Theme.HuhTheme(config.Interactive))

	if action == "list" {
		// Every group is hidden for list, so the form is complete by
		// construction and never runs; see getGroupModel.SkipProgram.
		m.book.form.State = huh.StateCompleted
	}

	return getGroupModel{
		get:    m,
		action: action,
	}
}

// shelfTabGroups returns the distinct tab group names across all non-deleted
// marks in the loaded shelves, sorted.
func shelfTabGroups(bs *book.BookShelves) []string {
	if bs == nil {
		return nil
	}
	var tags []string
	for _, shelf := range *bs {
		for _, col := range shelf.Collections {
			tags = append(tags, col.AllTags()...)
		}
	}
	return book.TabGroupNames(tags)
}

// groupMembers returns the titles and title-to-ID map of the non-deleted marks
// in a group, sorted by title.
func groupMembers(bs *book.BookShelves, group string) ([]string, map[string]string) {
	tag := book.TabGroupTag(group)
	if tag == "" || bs == nil {
		return nil, map[string]string{}
	}
	var titles []string
	ids := map[string]string{}
	for _, shelf := range *bs {
		for _, col := range shelf.Collections {
			for _, mark := range col.Marks {
				if mark.IsDeleted() {
					continue
				}
				if slices.Contains(mark.Tags, tag) {
					titles = append(titles, mark.Title)
					ids[mark.Title] = mark.ID
				}
			}
		}
	}
	slices.Sort(titles)
	return titles, ids
}
