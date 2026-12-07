// Package bridge exposes a small, gomobile-compatible API for Android.
//
// Keep exported signatures limited to primitive values, strings, and errors.
// Complex data crosses the language boundary as JSON to avoid gobind type
// restrictions and to keep the Kotlin API stable.
package bridge

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	wiiudownloader "github.com/Xpl0itU/WiiUDownloader"
)

const (
	bridgeVersion    = "0.1.0"
	maxCatalogBytes  = 128 << 20
	maxSearchResults = 5000
)

var catalogMu sync.RWMutex

// Engine is the Android-facing handle for catalog operations.
type Engine struct{}

// NewEngine creates an idle bridge handle.
func NewEngine() *Engine {
	return &Engine{}
}

// Version returns the bridge version for diagnostics.
func (e *Engine) Version() string {
	return bridgeVersion
}

// LoadCatalogJSON validates and installs a titles.json document.
//
// The JSON format is the same format written by the desktop application's
// title database importer (a JSON array of TitleEntry objects).
func (e *Engine) LoadCatalogJSON(catalogJSON string) error {
	if len(catalogJSON) == 0 {
		return fmt.Errorf("catalog JSON is empty")
	}
	if len(catalogJSON) > maxCatalogBytes {
		return fmt.Errorf("catalog JSON exceeds the %d-byte safety limit", maxCatalogBytes)
	}

	var entries []wiiudownloader.TitleEntry
	if err := json.Unmarshal([]byte(catalogJSON), &entries); err != nil {
		return fmt.Errorf("decode title catalog: %w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("catalog contains no title entries")
	}
	for i, entry := range entries {
		if entry.TitleID == 0 {
			return fmt.Errorf("catalog entry %d has an empty TitleID", i)
		}
		if strings.TrimSpace(entry.Name) == "" {
			return fmt.Errorf("catalog entry %d has an empty name", i)
		}
		if entry.Category > wiiudownloader.TITLE_CATEGORY_DISC {
			return fmt.Errorf("catalog entry %d has an unsupported category: %d", i, entry.Category)
		}
	}

	catalogMu.Lock()
	wiiudownloader.SetTitleDatabase(entries)
	catalogMu.Unlock()
	return nil
}

// CatalogCount returns the number of searchable (non-disc) catalog entries.
func (e *Engine) CatalogCount() int {
	catalogMu.RLock()
	defer catalogMu.RUnlock()
	return len(wiiudownloader.GetTitleEntries(wiiudownloader.TITLE_CATEGORY_ALL))
}

// CatalogLoaded reports whether a non-empty catalog has been installed.
func (e *Engine) CatalogLoaded() bool {
	return e.CatalogCount() > 0
}

// SearchTitles searches the installed catalog and returns a JSON array.
//
// category accepts -1 or TITLE_CATEGORY_ALL for all categories, otherwise a
// category value from the core package. regionMask is a bitwise OR of the
// MCP_REGION_* constants; zero means all regions. limit zero means no limit.
func (e *Engine) SearchTitles(query string, category int32, regionMask int32, limit int32) (string, error) {
	if category < -1 || category > int32(wiiudownloader.TITLE_CATEGORY_ALL) {
		return "", fmt.Errorf("unsupported title category: %d", category)
	}
	if regionMask < 0 || regionMask > 0x7f {
		return "", fmt.Errorf("invalid region mask: %d", regionMask)
	}
	if limit < 0 || limit > maxSearchResults {
		return "", fmt.Errorf("limit must be between 0 and %d", maxSearchResults)
	}

	needle := strings.ToLower(strings.TrimSpace(query))
	needle = strings.TrimPrefix(needle, "0x")
	catalogMu.RLock()
	defer catalogMu.RUnlock()

	entries := wiiudownloader.GetTitleEntries(wiiudownloader.TITLE_CATEGORY_ALL)
	results := make([]titleSummary, 0)
	for _, entry := range entries {
		if category >= 0 &&
			category != int32(wiiudownloader.TITLE_CATEGORY_ALL) &&
			int32(entry.Category) != category {
			continue
		}
		if regionMask != 0 && int32(entry.Region)&regionMask == 0 {
			continue
		}

		titleIDHex := fmt.Sprintf("%016x", entry.TitleID)
		if needle != "" &&
			!strings.Contains(strings.ToLower(entry.Name), needle) &&
			!strings.Contains(titleIDHex, needle) {
			continue
		}

		results = append(results, summarize(entry))
		if limit > 0 && int32(len(results)) >= limit {
			break
		}
	}

	encoded, err := json.Marshal(results)
	if err != nil {
		return "", fmt.Errorf("encode title search results: %w", err)
	}
	return string(encoded), nil
}

// GetTitleByID returns one catalog entry as JSON. The ID is hexadecimal,
// with or without the 0x prefix.
func (e *Engine) GetTitleByID(titleID string) (string, error) {
	normalized := strings.TrimSpace(titleID)
	normalized = strings.TrimPrefix(strings.TrimPrefix(normalized, "0x"), "0X")
	id, err := strconv.ParseUint(normalized, 16, 64)
	if err != nil {
		return "", fmt.Errorf("invalid hexadecimal Title ID: %w", err)
	}

	catalogMu.RLock()
	defer catalogMu.RUnlock()
	entry := wiiudownloader.GetTitleEntryFromTid(id)
	if entry.TitleID == 0 {
		return "", fmt.Errorf("title ID %016X was not found", id)
	}

	encoded, err := json.Marshal(summarize(entry))
	if err != nil {
		return "", fmt.Errorf("encode title entry: %w", err)
	}
	return string(encoded), nil
}

type titleSummary struct {
	Name         string `json:"name"`
	TitleID      string `json:"titleId"`
	Region       int    `json:"region"`
	RegionName   string `json:"regionName"`
	Category     int    `json:"category"`
	CategoryName string `json:"categoryName"`
	Kind         string `json:"kind"`
	Version      int    `json:"version"`
}

func summarize(entry wiiudownloader.TitleEntry) titleSummary {
	return titleSummary{
		Name:         entry.Name,
		TitleID:      fmt.Sprintf("%016X", entry.TitleID),
		Region:       int(entry.Region),
		RegionName:   wiiudownloader.GetFormattedRegion(entry.Region),
		Category:     int(entry.Category),
		CategoryName: categoryName(entry.Category),
		Kind:         wiiudownloader.GetFormattedKind(entry.TitleID),
		Version:      entry.Version,
	}
}

func categoryName(category uint8) string {
	switch category {
	case wiiudownloader.TITLE_CATEGORY_GAME:
		return "Game"
	case wiiudownloader.TITLE_CATEGORY_UPDATE:
		return "Update"
	case wiiudownloader.TITLE_CATEGORY_DLC:
		return "DLC"
	case wiiudownloader.TITLE_CATEGORY_DEMO:
		return "Demo"
	case wiiudownloader.TITLE_CATEGORY_DISC:
		return "Disc"
	default:
		return "Unknown"
	}
}
