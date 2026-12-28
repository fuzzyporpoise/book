package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"go.fuzzyporpoise.dev/book/pkg/book"
)

func testPaths(t *testing.T) Paths {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))

	paths := Paths{
		ShelfRoot:     filepath.Join(dir, "shelf.d"),
		CatalogFormat: "toml",
		ConfigFile:    filepath.Join(dir, "config"),
	}
	if err := os.MkdirAll(paths.ShelfRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	return paths
}

func writeShelfFile(t *testing.T, paths Paths, s *book.Shelf) {
	t.Helper()
	s.FilePath = ShelfPath(s.Name, paths)
	if err := CreateTOML(s); err != nil {
		t.Fatalf("write shelf file: %v", err)
	}
}

func sampleShelf() *book.Shelf {
	v2 := 2
	return &book.Shelf{
		SchemaVersion: &v2,
		ID:            book.GenerateShelfID("work"),
		Name:          "work",
		Description:   "work stuff",
		Collections: map[string]*book.Collection{
			"golang": {
				ID:          book.GenerateCollectionID("work", "golang"),
				Name:        "golang",
				Description: "go links",
				Marks: []*book.Mark{
					{ID: book.GenerateID("https://go.dev"), Title: "The Go Programming Language", URL: "https://go.dev", Tags: []string{"lang", "official"}},
					{ID: book.GenerateID("https://pkg.go.dev"), Title: "Golang patterns", URL: "https://pkg.go.dev", Tags: []string{"docs"}},
				},
			},
		},
	}
}

func TestOpenIndexCreatesSchema(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	for _, table := range []string{"shelves", "collections", "marks", "tags", "file_meta", "marks_fts"} {
		var name string
		err := ix.db.QueryRow(`SELECT name FROM sqlite_master WHERE type IN ('table','virtual') AND name = ?`, table).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}
}

func TestUpsertAndRead(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	s := sampleShelf()
	writeShelfFile(t, paths, s)
	if err := ix.UpsertShelf(s); err != nil {
		t.Fatalf("UpsertShelf: %v", err)
	}

	names, err := ix.ShelfNames()
	if err != nil {
		t.Fatalf("ShelfNames: %v", err)
	}
	if len(names) != 1 || names[0] != "work" {
		t.Fatalf("ShelfNames = %v, want [work]", names)
	}

	cols, err := ix.CollectionNames("work")
	if err != nil {
		t.Fatalf("CollectionNames: %v", err)
	}
	if len(cols) != 1 || cols[0] != "golang" {
		t.Fatalf("CollectionNames = %v, want [golang]", cols)
	}

	col, err := ix.Collection("work", "golang")
	if err != nil {
		t.Fatalf("Collection: %v", err)
	}
	if len(col.Marks) != 2 {
		t.Fatalf("Collection marks = %d, want 2", len(col.Marks))
	}
	if got := col.Marks[0].Tags; len(got) != 2 || got[0] != "lang" || got[1] != "official" {
		t.Fatalf("mark tags = %v, want [lang official]", got)
	}
}

func TestCollectionNotFound(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.CollectionNames("missing"); err == nil {
		t.Fatal("CollectionNames(missing) = nil error, want not-found error")
	}
	if _, err := ix.Collection("work", "nope"); err == nil {
		t.Fatal("Collection(work, nope) = nil error, want not-found error")
	}
}

func TestIndexPathOverride(t *testing.T) {
	paths := testPaths(t)

	dir := t.TempDir()
	paths.IndexPath = filepath.Join(dir, "custom", "my-index.db")

	if got := IndexPath(paths); got != paths.IndexPath {
		t.Fatalf("IndexPath = %q, want override %q", got, paths.IndexPath)
	}

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := os.Stat(paths.IndexPath); err != nil {
		t.Fatalf("index not created at override path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(paths.IndexPath), ".gitignore")); !os.IsNotExist(err) {
		t.Errorf("caller-managed index location should not get a .gitignore, stat err = %v", err)
	}

	s := sampleShelf()
	writeShelfFile(t, paths, s)
	if _, err := ix.Sync(paths); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	names, err := ix.ShelfNames()
	if err != nil {
		t.Fatalf("ShelfNames: %v", err)
	}
	if len(names) != 1 || names[0] != "work" {
		t.Fatalf("ShelfNames = %v, want [work]", names)
	}
}

func TestCollectionPopulatesShelfBackPointers(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	s := sampleShelf()
	s.CreatedAt = "2026-01-01T00:00:00Z"
	s.UpdatedAt = "2026-01-02T00:00:00Z"
	writeShelfFile(t, paths, s)
	if err := ix.UpsertShelf(s); err != nil {
		t.Fatalf("UpsertShelf: %v", err)
	}

	col, err := ix.Collection("work", "golang")
	if err != nil {
		t.Fatalf("Collection: %v", err)
	}

	shelf := col.Shelf
	if shelf == nil {
		t.Fatal("Collection returned a collection with no shelf back-pointer")
	}
	if shelf.ID != s.ID || shelf.Name != s.Name || shelf.Description != s.Description {
		t.Errorf("shelf = {ID:%q Name:%q Description:%q}, want {%q %q %q}",
			shelf.ID, shelf.Name, shelf.Description, s.ID, s.Name, s.Description)
	}
	if shelf.CreatedAt != s.CreatedAt || shelf.UpdatedAt != s.UpdatedAt {
		t.Errorf("shelf timestamps = %q/%q, want %q/%q",
			shelf.CreatedAt, shelf.UpdatedAt, s.CreatedAt, s.UpdatedAt)
	}
	if shelf.FilePath != s.FilePath {
		t.Errorf("shelf FilePath = %q, want %q", shelf.FilePath, s.FilePath)
	}
	if shelf.Collection("golang") != col {
		t.Error("shelf.Collections does not contain the returned collection")
	}
	for _, m := range col.Marks {
		if m.Shelf != shelf {
			t.Errorf("mark %q shelf back-pointer not wired to the returned shelf", m.ID)
		}
		if m.Collection != col {
			t.Errorf("mark %q collection back-pointer not wired to the returned collection", m.ID)
		}
	}
}

func TestRebuildFromDisk(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	report, err := ix.Rebuild(paths)
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if report.Indexed != 1 {
		t.Fatalf("Rebuild indexed = %d, want 1", report.Indexed)
	}

	names, err := ix.ShelfNames()
	if err != nil {
		t.Fatalf("ShelfNames: %v", err)
	}
	if len(names) != 1 || names[0] != "work" {
		t.Fatalf("ShelfNames = %v, want [work]", names)
	}
}

func TestSyncIncrementalAndPrune(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	// No changes: everything unchanged, nothing reindexed.
	report, err := ix.Sync(paths)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if report.Reindexed != 0 || report.Unchanged != 1 || report.Removed != 0 {
		t.Fatalf("Sync = %+v, want unchanged only", report)
	}

	// Add a mark and rewrite: should reindex exactly one file.
	s := sampleShelf()
	s.Collections["golang"].Marks = append(s.Collections["golang"].Marks,
		&book.Mark{ID: book.GenerateID("https://example.com"), Title: "Example", URL: "https://example.com", Tags: []string{"misc"}})
	writeShelfFile(t, paths, s)

	report, err = ix.Sync(paths)
	if err != nil {
		t.Fatalf("Sync after change: %v", err)
	}
	if report.Reindexed != 1 {
		t.Fatalf("Sync reindexed = %d, want 1", report.Reindexed)
	}

	col, err := ix.Collection("work", "golang")
	if err != nil {
		t.Fatalf("Collection: %v", err)
	}
	if len(col.Marks) != 3 {
		t.Fatalf("Collection marks = %d, want 3", len(col.Marks))
	}

	// Remove the file: should prune exactly one shelf.
	if err := os.Remove(s.FilePath); err != nil {
		t.Fatal(err)
	}
	report, err = ix.Sync(paths)
	if err != nil {
		t.Fatalf("Sync after remove: %v", err)
	}
	if report.Removed != 1 {
		t.Fatalf("Sync removed = %d, want 1", report.Removed)
	}
	names, err := ix.ShelfNames()
	if err != nil {
		t.Fatalf("ShelfNames: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("ShelfNames = %v, want empty", names)
	}
}

func TestSyncIgnoresContentUnchangedTouch(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	// Rewrite identical content: mtime changes but hash does not.
	writeShelfFile(t, paths, sampleShelf())

	report, err := ix.Sync(paths)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if report.Reindexed != 0 {
		t.Fatalf("Sync reindexed = %d, want 0 (hash unchanged)", report.Reindexed)
	}
}

func TestSearch(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	results, err := ix.Search("golang", "", "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("Search(golang) = %d results, want 1", len(results))
	}
	if results[0].Title != "Golang patterns" || results[0].Shelf != "work" || results[0].Collection != "golang" {
		t.Fatalf("Search result = %+v", results[0])
	}

	// URL token search should also match.
	results, err = ix.Search("pkg", "", "", nil)
	if err != nil {
		t.Fatalf("Search(pkg): %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("Search(pkg) = %d results, want 1", len(results))
	}
}

func TestSearchTagFilter(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	// "go" matches both marks; OR filter (lang OR docs) keeps both.
	results, err := ix.Search("go", "", "", [][]string{{"lang", "docs"}})
	if err != nil {
		t.Fatalf("Search OR: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("Search OR = %d results, want 2", len(results))
	}

	// Single tag filter narrows to the mark carrying "lang".
	results, err = ix.Search("go", "", "", [][]string{{"lang"}})
	if err != nil {
		t.Fatalf("Search single tag: %v", err)
	}
	if len(results) != 1 || results[0].Title != "The Go Programming Language" {
		t.Fatalf("Search single tag = %+v, want mark with lang", results)
	}

	// AND filter (lang AND official) matches only mark 1.
	results, err = ix.Search("go", "", "", [][]string{{"lang"}, {"official"}})
	if err != nil {
		t.Fatalf("Search AND: %v", err)
	}
	if len(results) != 1 || results[0].Title != "The Go Programming Language" {
		t.Fatalf("Search AND = %+v, want mark with lang+official", results)
	}

	// AND filter with no overlap matches nothing.
	results, err = ix.Search("go", "", "", [][]string{{"lang"}, {"docs"}})
	if err != nil {
		t.Fatalf("Search AND empty: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("Search AND empty = %d results, want 0", len(results))
	}
}

func TestSearchTagsOnly(t *testing.T) {
	paths := testPaths(t)
	writeShelfFile(t, paths, sampleShelf())

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	// Empty query with a tag filter returns every mark carrying that tag.
	results, err := ix.Search("", "", "", [][]string{{"docs"}})
	if err != nil {
		t.Fatalf("Search tags-only: %v", err)
	}
	if len(results) != 1 || results[0].Title != "Golang patterns" {
		t.Fatalf("Search tags-only = %+v, want mark with docs", results)
	}

	// Empty query with a shelf filter returns every mark in that shelf.
	results, err = ix.Search("", "work", "", nil)
	if err != nil {
		t.Fatalf("Search shelf-only: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("Search shelf-only = %d results, want 2", len(results))
	}
}

func TestSearchExcludesSoftDeleted(t *testing.T) {
	paths := testPaths(t)

	v2 := 2
	s := &book.Shelf{
		SchemaVersion: &v2,
		ID:            book.GenerateShelfID("work"),
		Name:          "work",
		Collections: map[string]*book.Collection{
			"golang": {
				ID:   book.GenerateCollectionID("work", "golang"),
				Name: "golang",
				Marks: []*book.Mark{
					{ID: book.GenerateID("https://go.dev"), Title: "The Go Programming Language", URL: "https://go.dev", Tags: []string{"lang"}},
					{ID: book.GenerateID("https://pkg.go.dev"), Title: "Golang patterns", URL: "https://pkg.go.dev", Tags: []string{"docs"}, DeletedAt: book.NowTimestamp()},
				},
			},
		},
	}
	writeShelfFile(t, paths, s)

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	results, err := ix.Search("go", "", "", nil)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].Title != "The Go Programming Language" {
		t.Fatalf("Search excluded soft-deleted = %+v, want only the non-deleted mark", results)
	}
}

func TestDeletedMarks(t *testing.T) {
	paths := testPaths(t)

	v2 := 2
	s := &book.Shelf{
		SchemaVersion: &v2,
		ID:            book.GenerateShelfID("work"),
		Name:          "work",
		Collections: map[string]*book.Collection{
			"golang": {
				ID:   book.GenerateCollectionID("work", "golang"),
				Name: "golang",
				Marks: []*book.Mark{
					{ID: book.GenerateID("https://go.dev"), Title: "The Go Programming Language", URL: "https://go.dev", Tags: []string{"lang"}},
					{ID: book.GenerateID("https://pkg.go.dev"), Title: "Golang patterns", URL: "https://pkg.go.dev", Tags: []string{"docs"}, DeletedAt: book.NowTimestamp()},
				},
			},
		},
	}
	writeShelfFile(t, paths, s)

	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	if _, err := ix.Rebuild(paths); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	deleted, err := ix.DeletedMarks("", "")
	if err != nil {
		t.Fatalf("DeletedMarks: %v", err)
	}
	if len(deleted) != 1 || deleted[0].Title != "Golang patterns" {
		t.Fatalf("DeletedMarks = %+v, want only the soft-deleted mark", deleted)
	}
	if deleted[0].ID != book.GenerateID("https://pkg.go.dev") {
		t.Fatalf("DeletedMarks ID = %q, want %q", deleted[0].ID, book.GenerateID("https://pkg.go.dev"))
	}

	filtered, err := ix.DeletedMarks("other", "")
	if err != nil {
		t.Fatalf("DeletedMarks filtered: %v", err)
	}
	if len(filtered) != 0 {
		t.Fatalf("DeletedMarks(other) = %+v, want empty", filtered)
	}
}

func TestTagNamesAndCounts(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	v2 := 2
	s := &book.Shelf{
		SchemaVersion: &v2,
		ID:            book.GenerateShelfID("work"),
		Name:          "work",
		Collections: map[string]*book.Collection{
			"golang": {
				ID:   book.GenerateCollectionID("work", "golang"),
				Name: "golang",
				Marks: []*book.Mark{
					{ID: book.GenerateID("https://a.dev"), Title: "A", URL: "https://a.dev", Tags: []string{"group:research", "go"}},
					{ID: book.GenerateID("https://b.dev"), Title: "B", URL: "https://b.dev", Tags: []string{"group:research", "group:reading"}},
					{ID: book.GenerateID("https://c.dev"), Title: "C", URL: "https://c.dev", Tags: []string{"group:reading"}, DeletedAt: "2026-01-01T00:00:00Z"},
				},
			},
		},
	}
	writeShelfFile(t, paths, s)
	if err := ix.UpsertShelf(s); err != nil {
		t.Fatalf("UpsertShelf: %v", err)
	}

	names, err := ix.TagNames("")
	if err != nil {
		t.Fatalf("TagNames: %v", err)
	}
	want := []string{"go", "group:reading", "group:research"}
	if len(names) != len(want) {
		t.Fatalf("TagNames = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("TagNames = %v, want %v", names, want)
		}
	}

	prefixed, err := ix.TagNames("group:")
	if err != nil {
		t.Fatalf("TagNames(group:): %v", err)
	}
	if len(prefixed) != 2 || prefixed[0] != "group:reading" || prefixed[1] != "group:research" {
		t.Fatalf("TagNames(group:) = %v, want [group:reading group:research]", prefixed)
	}

	counts, err := ix.TagCounts("group:")
	if err != nil {
		t.Fatalf("TagCounts: %v", err)
	}
	if len(counts) != 2 {
		t.Fatalf("TagCounts = %v, want 2 entries", counts)
	}
	byTag := map[string]int{}
	for _, tc := range counts {
		byTag[tc.Tag] = tc.Count
	}
	if byTag["group:research"] != 2 || byTag["group:reading"] != 1 {
		t.Fatalf("TagCounts = %v, want research=2 reading=1 (deleted mark excluded)", counts)
	}
}

func TestTagNamesLikeEscaping(t *testing.T) {
	paths := testPaths(t)
	ix, err := OpenIndex(paths)
	if err != nil {
		t.Fatalf("OpenIndex: %v", err)
	}
	defer func() { _ = ix.Close() }()

	v2 := 2
	s := &book.Shelf{
		SchemaVersion: &v2,
		ID:            book.GenerateShelfID("work"),
		Name:          "work",
		Collections: map[string]*book.Collection{
			"golang": {
				ID:   book.GenerateCollectionID("work", "golang"),
				Name: "golang",
				Marks: []*book.Mark{
					{ID: book.GenerateID("https://a.dev"), Title: "A", URL: "https://a.dev", Tags: []string{"100%done", "group:x"}},
				},
			},
		},
	}
	writeShelfFile(t, paths, s)
	if err := ix.UpsertShelf(s); err != nil {
		t.Fatalf("UpsertShelf: %v", err)
	}

	// A literal '%' prefix must not act as a wildcard.
	names, err := ix.TagNames("100%")
	if err != nil {
		t.Fatalf("TagNames: %v", err)
	}
	if len(names) != 1 || names[0] != "100%done" {
		t.Fatalf("TagNames(100%%) = %v, want [100%%done]", names)
	}

	none, err := ix.TagNames("100_")
	if err != nil {
		t.Fatalf("TagNames: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("TagNames(100_) = %v, want empty (underscore must be literal)", none)
	}
}
