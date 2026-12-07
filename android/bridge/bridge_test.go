package bridge

import (
	"encoding/json"
	"strings"
	"testing"

	wiiudownloader "github.com/Xpl0itU/WiiUDownloader"
)

func sampleCatalogJSON() string {
	return `[
		{"Name":"The Legend of Zelda: Breath of the Wild","TitleID":1407385627607040,"Region":2,"Key":0,"Category":0,"Version":160},
		{"Name":"Zelda Breath of the Wild Update","TitleID":1407428577282048,"Region":2,"Key":0,"Category":1,"Version":208},
		{"Name":"Mario Kart 8","TitleID":1407385627608000,"Region":4,"Key":0,"Category":0,"Version":64}
	]`
}

func TestLoadAndSearchCatalog(t *testing.T) {
	engine := NewEngine()
	if err := engine.LoadCatalogJSON(sampleCatalogJSON()); err != nil {
		t.Fatalf("LoadCatalogJSON() error = %v", err)
	}
	if got := engine.CatalogCount(); got != 3 {
		t.Fatalf("CatalogCount() = %d, want 3", got)
	}

	raw, err := engine.SearchTitles("zelda", -1, 0, 0)
	if err != nil {
		t.Fatalf("SearchTitles() error = %v", err)
	}
	var got []titleSummary
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("SearchTitles() returned invalid JSON: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("SearchTitles() returned %d results, want 2", len(got))
	}
	if !strings.Contains(got[0].TitleID, "00050000") {
		t.Fatalf("unexpected TitleID encoding: %s", got[0].TitleID)
	}
}

func TestSearchFilters(t *testing.T) {
	engine := NewEngine()
	if err := engine.LoadCatalogJSON(sampleCatalogJSON()); err != nil {
		t.Fatal(err)
	}

	raw, err := engine.SearchTitles("", int32(wiiudownloader.TITLE_CATEGORY_GAME), int32(wiiudownloader.MCP_REGION_USA), 1)
	if err != nil {
		t.Fatal(err)
	}
	var got []titleSummary
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "The Legend of Zelda: Breath of the Wild" {
		t.Fatalf("unexpected filtered results: %+v", got)
	}
}

func TestLoadCatalogRejectsInvalidInput(t *testing.T) {
	engine := NewEngine()
	cases := []string{"", "{", "[]", `[{"Name":"","TitleID":1}]`}
	for _, input := range cases {
		if err := engine.LoadCatalogJSON(input); err == nil {
			t.Fatalf("LoadCatalogJSON(%q) unexpectedly succeeded", input)
		}
	}
}

func TestGetTitleByID(t *testing.T) {
	engine := NewEngine()
	if err := engine.LoadCatalogJSON(sampleCatalogJSON()); err != nil {
		t.Fatal(err)
	}
	raw, err := engine.GetTitleByID("0x0005000010100000")
	if err != nil {
		t.Fatalf("GetTitleByID() error = %v", err)
	}
	if !strings.Contains(raw, "The Legend of Zelda") {
		t.Fatalf("unexpected title JSON: %s", raw)
	}
}
