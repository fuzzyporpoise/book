package cmd

import (
	"fmt"

	"go.fuzzyporpoise.dev/book/internal/model"
	"go.fuzzyporpoise.dev/book/internal/theme"
	"go.fuzzyporpoise.dev/book/pkg/book"
	"go.fuzzyporpoise.dev/book/pkg/catalog"
	"go.fuzzyporpoise.dev/book/pkg/web"
)

// groupOpenConfirmThreshold is the member count past which `group open` asks
// for confirmation before launching a browser tab per member. Groups are global
// by nature (a tag lives on a mark, not a shelf), so a group can span shelves
// and collections.
const groupOpenConfirmThreshold = 10

// groups lists the distinct tab groups with their non-deleted member counts.
func groups(cache *indexCache, bs *book.BookShelves, format string, config *theme.UIConfig) error {
	if config.Interactive {
		return runProgram(groupRootScreen(bs, config, "list"))
	}

	idx, err := cache.sync(config.Config)
	if err != nil {
		return err
	}
	counts, err := idx.TagCounts(book.TabGroupPrefix)
	if err != nil {
		return err
	}

	// Strip the reserved prefix for display so users see group names.
	named := make([]catalog.TagCount, 0, len(counts))
	for _, tc := range counts {
		name := book.TabGroupName(tc.Tag)
		if name == "" {
			continue
		}
		named = append(named, catalog.TagCount{Tag: name, Count: tc.Count})
	}

	switch format {
	case "json":
		return printCatalog(named, format)
	case "toml":
		return printCatalog(catalog.TagCountList{Tags: named}, format)
	default:
		for _, tc := range named {
			fmt.Printf("%s %d\n", tc.Tag, tc.Count)
		}
		return nil
	}
}

// addGroup adds a mark to a tab group by merging the group tag into the mark's
// existing tags. It never replaces the tag slice, so ordinary tags and other
// group memberships are preserved.
func addGroup(bs *book.BookShelves, name, id string) error {
	if err := requireFlags("name", name, "id", id); err != nil {
		return err
	}
	target := bs.FindMarkByID(id)
	if target == nil {
		return fmt.Errorf("mark with id %q not found", id)
	}
	target.Tags = book.AddTabGroup(target.Tags, name)
	target.Touch()
	return catalog.UpdateShelfFile(target.Shelf)
}

// removeGroup removes a mark from a tab group by dropping only the group tag,
// leaving every other tag intact.
func removeGroup(bs *book.BookShelves, name, id string) error {
	if err := requireFlags("name", name, "id", id); err != nil {
		return err
	}
	target := bs.FindMarkByID(id)
	if target == nil {
		return fmt.Errorf("mark with id %q not found", id)
	}
	target.Tags = book.RemoveTabGroup(target.Tags, name)
	target.Touch()
	return catalog.UpdateShelfFile(target.Shelf)
}

// openGroup opens every non-deleted member URL of a group. Each URL is printed
// before launching so non-browser environments still get usable output, and a
// per-URL failure is reported without aborting the rest.
func openGroup(cache *indexCache, bs *book.BookShelves, name string, printOnly, confirmed bool, config *theme.UIConfig) error {
	if err := requireFlag("name", name); err != nil {
		if !config.Interactive {
			return err
		}
		return runProgram(groupRootScreen(bs, config, "open"))
	}
	idx, err := cache.sync(config.Config)
	if err != nil {
		return err
	}

	results, err := idx.Search("", "", "", [][]string{{book.TabGroupTag(name)}})
	if err != nil {
		return err
	}

	urls := make([]string, 0, len(results))
	for _, r := range results {
		urls = append(urls, r.URL)
	}
	if len(urls) == 0 {
		return fmt.Errorf("group %q has no members", name)
	}

	for _, url := range urls {
		fmt.Println(url)
	}
	if printOnly {
		return nil
	}

	if !confirmed && len(urls) > groupOpenConfirmThreshold {
		return fmt.Errorf("group %q has %d members; pass --yes to open them all", name, len(urls))
	}

	if err := web.OpenURLs(urls); err != nil {
		return fmt.Errorf("open group %q: %w", name, err)
	}
	return nil
}

func groupRootScreen(bs *book.BookShelves, config *theme.UIConfig, action string) model.RootScreen {
	return model.RootScreen{
		Model: model.GetGroupForm(bs, config, action),
	}
}
