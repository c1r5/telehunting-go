package scan

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
)

const stateFile = "scan-state.json"

var (
	errStateMissing  = errors.New("estado ausente")
	errStateInvalid  = errors.New("estado inválido")
	errStateMismatch = errors.New("estado incompatível")
)

type cursor struct {
	OffsetID int          `json:"offset_id"`
	Accepted int          `json:"accepted"`
	Texts    []SourceText `json:"texts"`
}

type pendingJob struct {
	Input      string `json:"input"`
	Normalized string `json:"normalized"`
	Depth      int    `json:"depth"`
	From       string `json:"from"`
}

type checkpoint struct {
	Depth           int               `json:"depth"`
	Seeds           []string          `json:"seeds"`
	LookbackSeconds int64             `json:"lookback_seconds"`
	Keywords        []string          `json:"keywords"`
	Seen            []string          `json:"seen"`
	Entries         []Entry           `json:"entries"`
	Texts           []SourceText      `json:"texts"`
	Links           []Link            `json:"links"`
	Level           int               `json:"level"`
	Pending         []pendingJob      `json:"pending"`
	Reading         map[string]cursor `json:"reading"`
	Done            bool              `json:"done"`
	Valid           int               `json:"valid"`
}

type stateStore struct {
	mu     sync.Mutex
	cp     checkpoint
	err    error
	scanID string
	memory bool
}

func loadCheckpoint() (checkpoint, error) {
	body, err := os.ReadFile(stateFile)
	if err != nil {
		if os.IsNotExist(err) {
			return checkpoint{}, errStateMissing
		}
		return checkpoint{}, err
	}
	var cp checkpoint
	if err := json.Unmarshal(body, &cp); err != nil {
		return checkpoint{}, errStateInvalid
	}
	return normalize(cp), nil
}

func normalize(cp checkpoint) checkpoint {
	if cp.Seeds == nil {
		cp.Seeds = []string{}
	}
	if cp.Keywords == nil {
		cp.Keywords = []string{}
	}
	if cp.Seen == nil {
		cp.Seen = []string{}
	}
	if cp.Entries == nil {
		cp.Entries = []Entry{}
	}
	if cp.Texts == nil {
		cp.Texts = []SourceText{}
	}
	if cp.Links == nil {
		cp.Links = []Link{}
	}
	if cp.Pending == nil {
		cp.Pending = []pendingJob{}
	}
	if cp.Reading == nil {
		cp.Reading = map[string]cursor{}
	}
	return cp
}

func sameRun(saved, want checkpoint) bool {
	return saved.Depth == want.Depth &&
		saved.LookbackSeconds == want.LookbackSeconds &&
		slices.Equal(saved.Seeds, want.Seeds) &&
		slices.Equal(saved.Keywords, want.Keywords)
}

func reportFrom(cp checkpoint) Report {
	cp = normalize(cp)
	entries := append([]Entry(nil), cp.Entries...)
	sortEntries(entries)
	links := append([]Link(nil), cp.Links...)
	return Report{Depth: cp.Depth, Entries: entries, Links: links, Valid: cp.Valid}
}

func (cp checkpoint) resumeItems() []parsed {
	out := make([]parsed, 0, len(cp.Pending))
	for _, job := range cp.Pending {
		seed, err := Parse(job.Input)
		if err != nil {
			out = append(out, parsed{view: Entry{
				Input: job.Input, Normalized: job.Normalized, Depth: job.Depth, From: job.From, Error: ErrInvalid.Error(),
			}})
			continue
		}
		out = append(out, parsed{
			seed: seed,
			ok:   true,
			view: Entry{Input: job.Input, Normalized: job.Normalized, Depth: job.Depth, From: job.From},
		})
	}
	return out
}

func seenMap(cp checkpoint) map[string]struct{} {
	seen := map[string]struct{}{}
	for _, norm := range cp.Seen {
		if norm != "" {
			seen[norm] = struct{}{}
		}
	}
	for _, entry := range cp.Entries {
		if entry.Normalized != "" {
			seen[entry.Normalized] = struct{}{}
		}
	}
	for _, job := range cp.Pending {
		if job.Normalized != "" {
			seen[job.Normalized] = struct{}{}
		}
	}
	return seen
}

func seenKeys(seen map[string]struct{}) []string {
	keys := make([]string, 0, len(seen))
	for key := range seen {
		if key != "" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func (s *stateStore) write() error {
	s.cp = normalize(s.cp)
	if s.memory {
		return nil
	}
	body, err := json.MarshalIndent(s.cp, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	file, err := os.CreateTemp(".", ".scan-state-")
	if err != nil {
		return err
	}
	name := file.Name()
	_, err = file.Write(body)
	if err == nil {
		err = file.Close()
	} else {
		file.Close()
	}
	if err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, stateFile); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func (s *stateStore) noteErr(err error) {
	if err != nil && s.err == nil {
		s.err = err
	}
}

func (s *stateStore) takeErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *stateStore) level() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cp.Level
}

func (s *stateStore) page(norm string) cursor {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.cp.Reading[norm]
	cur.Texts = append([]SourceText(nil), cur.Texts...)
	return cur
}

func (s *stateStore) advance(level int, items []parsed, seen map[string]struct{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cp.Level = level
	s.cp.Done = false
	s.cp.Pending = nil
	for _, item := range items {
		if !item.ok {
			continue
		}
		s.cp.Pending = append(s.cp.Pending, pendingJob{
			Input:      item.view.Input,
			Normalized: item.view.Normalized,
			Depth:      item.view.Depth,
			From:       item.view.From,
		})
	}
	s.cp.Seen = seenKeys(seen)
	err := s.write()
	s.noteErr(err)
	return err
}

func (s *stateStore) savePage(norm string, cur cursor) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cp.Reading == nil {
		s.cp.Reading = map[string]cursor{}
	}
	cur.Texts = append([]SourceText(nil), cur.Texts...)
	s.cp.Reading[norm] = cur
	err := s.write()
	s.noteErr(err)
	return err
}

func (s *stateStore) finish(entry Entry, texts []SourceText) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cp.Entries = append(s.cp.Entries, entry)
	s.cp.Texts = append(s.cp.Texts, texts...)
	delete(s.cp.Reading, entry.Normalized)
	kept := make([]pendingJob, 0, len(s.cp.Pending))
	for _, job := range s.cp.Pending {
		if job.Normalized == entry.Normalized && job.Input == entry.Input {
			continue
		}
		kept = append(kept, job)
	}
	s.cp.Pending = kept
	err := s.write()
	s.noteErr(err)
	return err
}

func (s *stateStore) markDone() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cp.Done = true
	s.cp.Pending = []pendingJob{}
	s.cp.Reading = map[string]cursor{}
	err := s.write()
	s.noteErr(err)
	return err
}

func (s *stateStore) saveReport(entries []Entry, texts []SourceText, links []Link) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cp.Entries = append([]Entry(nil), entries...)
	s.cp.Texts = append([]SourceText(nil), texts...)
	s.cp.Links = append([]Link(nil), links...)
	err := s.write()
	s.noteErr(err)
	return err
}

func (s *stateStore) snapshot() (entries []Entry, texts []SourceText, reading []SourceText) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries = append([]Entry(nil), s.cp.Entries...)
	texts = append([]SourceText(nil), s.cp.Texts...)
	for _, cur := range s.cp.Reading {
		reading = append(reading, cur.Texts...)
	}
	return entries, texts, reading
}
