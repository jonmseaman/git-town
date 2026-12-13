package dialog

import (
	"regexp"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/git-town/git-town/v24/internal/cli/clidomain"
	"github.com/git-town/git-town/v24/internal/cli/dialog/dialogcomponents"
	"github.com/git-town/git-town/v24/internal/cli/dialog/dialogcomponents/list"
	"github.com/git-town/git-town/v24/internal/cli/dialog/dialogdomain"
	"github.com/git-town/git-town/v24/internal/config/configdomain"
	"github.com/git-town/git-town/v24/internal/git/gitdomain"
	"github.com/git-town/git-town/v24/internal/gohacks/slice"
	"github.com/git-town/git-town/v24/internal/messages"
	"github.com/git-town/git-town/v24/internal/regexes"
	"github.com/git-town/git-town/v24/pkg/colors"
	. "github.com/git-town/git-town/v24/pkg/prelude"
	"github.com/muesli/termenv"
)

type SwitchBranchEntry struct {
	Branch        gitdomain.LocalBranchName
	Indentation   string
	OtherWorktree bool
	Type          configdomain.BranchType
}

func (sbe SwitchBranchEntry) String() string {
	return sbe.Indentation + sbe.Branch.String()
}

type SwitchBranchEntries []SwitchBranchEntry

// NewSwitchBranchEntries provides the entries for the "switch branch" components.
func NewSwitchBranchEntries(args NewSwitchBranchEntriesArgs) SwitchBranchEntries {
	entries := make(SwitchBranchEntries, 0, args.Lineage.Len())
	roots := args.Lineage.Roots()
	switch args.Order {
	case configdomain.OrderAsc:
		slice.NaturalSort(roots)
	case configdomain.OrderDesc:
		slice.NaturalSortReverse(roots)
	}
	if mainBranch, hasMainBranch := args.MainBranch.Get(); hasMainBranch {
		if !roots.Contains(mainBranch) {
			roots = append(roots, mainBranch)
		}
		roots = roots.Hoist(mainBranch)
	}
	// add all entries from the lineage
	for _, root := range roots {
		layoutBranches(layoutBranchesArgs{
			branch:            root,
			branchesAndTypes:  args.BranchesAndTypes,
			branchInfos:       args.BranchInfos,
			branchTypes:       args.BranchTypes,
			excludeBranches:   args.ExcludeBranches,
			indentation:       "",
			lineage:           args.Lineage,
			order:             args.Order,
			regexes:           args.Regexes,
			result:            &entries,
			showAllBranches:   args.ShowAllBranches,
			unknownBranchType: args.UnknownBranchType,
		})
	}
	// add branches not in the lineage
	branchesInLineage := args.Lineage.BranchesWithParents()
	for _, branchInfo := range args.BranchInfos {
		localBranch := branchInfo.LocalBranchName()
		if slices.Contains(roots, localBranch) {
			continue
		}
		if slices.Contains(branchesInLineage, localBranch) {
			continue
		}
		if entries.ContainsBranch(localBranch) {
			continue
		}
		layoutBranches(layoutBranchesArgs{
			branch:            localBranch,
			branchesAndTypes:  args.BranchesAndTypes,
			branchInfos:       args.BranchInfos,
			branchTypes:       args.BranchTypes,
			excludeBranches:   args.ExcludeBranches,
			indentation:       "",
			lineage:           args.Lineage,
			order:             args.Order,
			regexes:           args.Regexes,
			result:            &entries,
			showAllBranches:   args.ShowAllBranches,
			unknownBranchType: args.UnknownBranchType,
		})
	}
	return entries
}

func (sbes SwitchBranchEntries) ContainsBranch(branch gitdomain.LocalBranchName) bool {
	for _, entry := range sbes {
		if entry.Branch == branch {
			return true
		}
	}
	return false
}

func (sbes SwitchBranchEntries) IndexOf(branch gitdomain.LocalBranchName) int {
	for e, entry := range sbes {
		if entry.Branch == branch {
			return e
		}
	}
	return 0
}

// EntryData encapsulates logic around showing all or only local branches.
type EntryData struct {
	EntriesAll      SwitchBranchEntries      // entries for the dialog when "show all branches" is enabled
	EntriesLocal    SwitchBranchEntries      // entries for the dialog when "show all branches" is disabled
	ShowAllBranches configdomain.AllBranches // whether to show all branches or only local branches
}

// provides the correct entries for the current configuration
func (entries *EntryData) entries() SwitchBranchEntries {
	if entries.ShowAllBranches {
		return entries.EntriesAll
	}
	return entries.EntriesLocal
}

// toggles between "show all branches" and "show local branches"
func (entries *EntryData) toggle() {
	entries.ShowAllBranches = !entries.ShowAllBranches
}

type SwitchModel struct {
	list.List[SwitchBranchEntry]
	DisableBranchesInOtherWorktrees bool // whether branches that are active in other worktrees cannot be selected
	DisplayBranchTypes              configdomain.DisplayTypes
	EntryData                       EntryData
	InitialBranchPos                Option[int]    // position of the currently checked out branch in the list
	Title                           Option[string] // optional title to display above the branch tree
	UncommittedChanges              bool           // whether the workspace has uncommitted changes
}

func (self SwitchModel) Init() tea.Cmd {
	return nil
}

func (self SwitchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) { //nolint:ireturn
	keyMsg, isKeyMsg := msg.(tea.KeyMsg)
	if !isKeyMsg {
		return self, nil
	}
	if handled, code := self.List.HandleKey(keyMsg); handled {
		return self, code
	}
	if keyMsg.Type == tea.KeyEnter {
		self.Status = list.StatusDone
		return self, tea.Quit
	}
	if keyMsg.String() == "o" {
		self.Status = list.StatusDone
		return self, tea.Quit
	}
	if keyMsg.String() == "a" {
		self.EntryData.toggle()
		self.List = list.NewList(newSwitchBranchListEntries(self.EntryData.entries(), self.DisableBranchesInOtherWorktrees), min(self.Cursor, len(self.EntryData.EntriesLocal)-1))
		return self, nil
	}
	return self, nil
}

func (self SwitchModel) View() string {
	s := strings.Builder{}
	if self.Status != list.StatusActive {
		return ""
	}
	if title, hasTitle := self.Title.Get(); hasTitle {
		s.WriteString("\n")
		s.WriteString(colors.Bold().Styled(title))
		s.WriteString("\n\n")
	}
	if self.UncommittedChanges {
		s.WriteString("\n")
		s.WriteString(colors.BoldCyan().Styled(messages.SwitchUncommittedChanges))
		s.WriteString("\n\n")
	}
	window := slice.Window(slice.WindowArgs{
		CursorPos:    self.Cursor,
		ElementCount: len(self.Entries),
		WindowSize:   dialogcomponents.WindowSize,
	})
	for i := window.StartRow; i < window.EndRow; i++ {
		entry := self.Entries[i]
		isSelected := i == self.Cursor
		initialBranchPos, hasInitialBranchPos := self.InitialBranchPos.Get()
		isInitial := hasInitialBranchPos && i == initialBranchPos
		switch {
		case isSelected:
			color := self.Colors.Selection
			if entry.Data.OtherWorktree {
				color = color.Faint()
			}
			s.WriteString(color.Styled("> " + entry.Text))
		case isInitial:
			color := self.Colors.Initial
			if entry.Data.OtherWorktree {
				color = color.Faint()
			}
			s.WriteString(color.Styled("* " + entry.Text))
		case entry.Data.OtherWorktree:
			s.WriteString(colors.Faint().Styled("+ " + entry.Text))
		default:
			color := termenv.String()
			if entry.Data.OtherWorktree {
				color = color.Faint()
			}
			s.WriteString(color.Styled("  " + entry.Text))
		}
		if self.DisplayBranchTypes.ShouldDisplayType(entry.Data.Type) {
			s.WriteString("  ")
			s.WriteString(colors.Faint().Styled("(" + entry.Data.Type.String() + ")"))
		}
		s.WriteRune('\n')
	}
	s.WriteString("\n\n  ")
	// up
	s.WriteString(self.Colors.HelpKey.Styled("↑"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("k"))
	s.WriteString(self.Colors.Help.Styled(" up   "))
	// down
	s.WriteString(self.Colors.HelpKey.Styled("↓"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("j"))
	s.WriteString(self.Colors.Help.Styled(" down   "))
	// left
	s.WriteString(self.Colors.HelpKey.Styled("←"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("u"))
	s.WriteString(self.Colors.Help.Styled(" 10 up   "))
	// right
	s.WriteString(self.Colors.HelpKey.Styled("→"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("d"))
	s.WriteString(self.Colors.Help.Styled(" 10 down   "))
	// toggle all branches
	s.WriteString(self.Colors.HelpKey.Styled("a"))
	s.WriteString(self.Colors.Help.Styled(" all   "))
	// accept
	s.WriteString(self.Colors.HelpKey.Styled("enter"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("o"))
	s.WriteString(self.Colors.Help.Styled(" accept   "))
	// abort
	s.WriteString(self.Colors.HelpKey.Styled("q"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("esc"))
	s.WriteString(self.Colors.Help.Styled("/"))
	s.WriteString(self.Colors.HelpKey.Styled("ctrl-c"))
	s.WriteString(self.Colors.Help.Styled(" abort"))
	return s.String()
}

type NewSwitchBranchEntriesArgs struct {
	BranchesAndTypes  configdomain.BranchesAndTypes
	BranchInfos       gitdomain.BranchInfos
	BranchTypes       []configdomain.BranchType
	ExcludeBranches   gitdomain.LocalBranchNames
	Lineage           configdomain.Lineage
	MainBranch        Option[gitdomain.LocalBranchName]
	Order             configdomain.Order
	Regexes           []*regexp.Regexp
	ShowAllBranches   configdomain.AllBranches
	UnknownBranchType configdomain.UnknownBranchType
}

func SwitchBranch(args SwitchBranchArgs) (gitdomain.LocalBranchName, dialogdomain.Exit, error) {
	if err := args.Interactive.Check(); err != nil {
		return "", true, err
	}
	entries := args.EntryData.entries()
	initialBranchPos := None[int]()
	if currentBranch, has := args.CurrentBranch.Get(); has {
		initialBranchPos = Some(entries.IndexOf(currentBranch))
	}
	dialogProgram := dialogcomponents.NewProgram(args.InputName, args.Inputs.Next(), SwitchModel{
		DisableBranchesInOtherWorktrees: args.DisableBranchesInOtherWorktrees,
		DisplayBranchTypes:              args.DisplayBranchTypes,
		EntryData:                       args.EntryData,
		InitialBranchPos:                initialBranchPos,
		List:                            list.NewList(newSwitchBranchListEntries(entries, args.DisableBranchesInOtherWorktrees), args.Cursor),
		Title:                           args.Title,
		UncommittedChanges:              args.UncommittedChanges,
	})
	dialogResult, err := dialogProgram.Run()
	result := dialogResult.(SwitchModel)
	selectedData := result.List.SelectedData()
	return selectedData.Branch, result.Aborted(), err
}

type SwitchBranchArgs struct {
	CurrentBranch                   Option[gitdomain.LocalBranchName]
	Cursor                          int
	DisableBranchesInOtherWorktrees bool
	DisplayBranchTypes              configdomain.DisplayTypes
	EntryData                       EntryData
	InputName                       string
	Inputs                          dialogcomponents.Inputs
	Interactive                     clidomain.Interactive
	Title                           Option[string]
	UncommittedChanges              bool
}

// layoutBranches adds entries for the given branch and its children to the given entry list.
// The entries are indented according to their position in the given lineage:
// the children of a root branch are indented one level,
// a branch that is the only visible child of its parent stays at its parent's indentation
// so that long stacks don't drift to the right, and is marked with onlyChildMarker
// to show that it hangs off the line above,
// and where the tree forks, each subtree is indented one more level per generation
// so that sibling stacks remain distinguishable.
func layoutBranches(args layoutBranchesArgs) {
	node, hasNode := buildBranchLayoutNode(args).Get()
	if !hasNode {
		return
	}
	node.place(branchPlacement{
		belowFork:   false,
		indentation: args.indentation,
		isOnlyChild: false,
		isRoot:      true,
	}, args.result)
}

// onlyChildMarker replaces the last indentation level of a branch
// that is displayed at the same indentation as its parent.
const onlyChildMarker = "└ "

// buildBranchLayoutNode provides the visible part of the branch tree rooted at the given branch.
// It returns None if neither the branch nor any of its descendants are displayed.
func buildBranchLayoutNode(args layoutBranchesArgs) Option[branchLayoutNode] {
	if args.excludeBranches.Contains(args.branch) {
		return None[branchLayoutNode]()
	}
	entry := None[SwitchBranchEntry]()
	if args.branchInfos.HasLocalBranch(args.branch) || args.showAllBranches.Enabled() {
		branchInfo, hasBranchInfo := args.branchInfos.FindByLocalName(args.branch).Get()
		otherWorktree := hasBranchInfo && branchInfo.SyncStatus == gitdomain.SyncStatusOtherWorktree
		branchType, hasBranchType := args.branchesAndTypes[args.branch]
		if !hasBranchType && len(args.branchTypes) > 0 {
			branchType = args.unknownBranchType.BranchType()
		}
		hasCorrectBranchType := len(args.branchTypes) == 0 || slices.Contains(args.branchTypes, branchType)
		matchesRegex := args.regexes.Matches(args.branch.String())
		if hasCorrectBranchType && matchesRegex {
			entry = Some(SwitchBranchEntry{
				Branch:        args.branch,
				Indentation:   "",
				OtherWorktree: otherWorktree,
				Type:          branchType,
			})
		}
	}
	children := []branchLayoutNode{}
	for _, child := range args.lineage.Children(args.branch, args.order) {
		childArgs := args
		childArgs.branch = child
		if childNode, hasChildNode := buildBranchLayoutNode(childArgs).Get(); hasChildNode {
			children = append(children, childNode)
		}
	}
	if entry.IsNone() && len(children) == 0 {
		return None[branchLayoutNode]()
	}
	return Some(branchLayoutNode{children: children, entry: entry})
}

// branchLayoutNode is a branch in the displayed branch tree.
// Its entry is None if the branch itself is not displayed but some of its descendants are.
type branchLayoutNode struct {
	children []branchLayoutNode
	entry    Option[SwitchBranchEntry]
}

// branchPlacement describes where a branchLayoutNode goes in the displayed tree.
type branchPlacement struct {
	belowFork   bool   // whether an ancestor of the branch has more than one visible child
	indentation string // the indentation of the branch
	isOnlyChild bool   // whether the branch is displayed at its parent's indentation
	isRoot      bool   // whether the branch has no parent
}

// place appends the entries of this node and its descendants to the given list.
func (self branchLayoutNode) place(placement branchPlacement, result *SwitchBranchEntries) {
	if entry, hasEntry := self.entry.Get(); hasEntry {
		entry.Indentation = placement.indentation
		if placement.isOnlyChild {
			entry.Indentation = strings.TrimSuffix(placement.indentation, "  ") + onlyChildMarker
		}
		*result = append(*result, entry)
	}
	isFork := len(self.children) > 1
	indentChildren := placement.isRoot || isFork || placement.belowFork
	childIndentation := placement.indentation
	if indentChildren {
		childIndentation += "  "
	}
	for _, child := range self.children {
		child.place(branchPlacement{
			belowFork:   placement.belowFork || isFork,
			indentation: childIndentation,
			isOnlyChild: !indentChildren,
			isRoot:      false,
		}, result)
	}
}

type layoutBranchesArgs struct {
	branch            gitdomain.LocalBranchName
	branchesAndTypes  configdomain.BranchesAndTypes
	branchInfos       gitdomain.BranchInfos
	branchTypes       []configdomain.BranchType
	excludeBranches   gitdomain.LocalBranchNames
	indentation       string
	lineage           configdomain.Lineage
	order             configdomain.Order
	regexes           regexes.Regexes
	result            *SwitchBranchEntries
	showAllBranches   configdomain.AllBranches
	unknownBranchType configdomain.UnknownBranchType
}

func newSwitchBranchListEntries(switchBranchEntries []SwitchBranchEntry, disableBranchesInOtherWorktrees bool) list.Entries[SwitchBranchEntry] {
	result := make(list.Entries[SwitchBranchEntry], len(switchBranchEntries))
	for e, entry := range switchBranchEntries {
		result[e] = list.Entry[SwitchBranchEntry]{
			Data:     entry,
			Disabled: disableBranchesInOtherWorktrees && entry.OtherWorktree,
			Text:     entry.String(),
		}
	}
	return result
}
