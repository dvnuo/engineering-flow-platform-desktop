package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
)

// MaxNotes is how many notes are kept, and MaxNoteLength how long one may
// be: a note is a sentence, and all of them are before the main assistant on
// every turn.
const (
	MaxNotes      = 60
	MaxNoteLength = 400
)

// Note is something the member asked their main assistant to keep: a
// preference or a convention of theirs, in a sentence. The notes are the
// member's, not one assistant's: whichever assistant is the main one has them.
type Note struct {
	ID   string    `json:"id"`
	Text string    `json:"text"`
	Made time.Time `json:"made"`
	// By says who wrote it down: "assistant" for one the main assistant kept
	// when asked, "member" for one the member wrote in Spark.
	By string `json:"by"`
}

// Who wrote a note down.
const (
	NoteByAssistant = "assistant"
	NoteByMember    = "member"
)

// ErrNotesFull says there is no room for another note.
var ErrNotesFull = errors.New("there are as many notes as are kept")

func (s *Store) notesLocked() []Note {
	list := []Note{}
	_ = s.read("notes.json", &list)
	return list
}

// Notes returns the notes, oldest first.
func (s *Store) Notes() []Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notesLocked()
}

// AddNote keeps a note and returns it. One with the same words is not kept
// twice: the one there is is returned, and added is false.
func (s *Store) AddNote(text, by string) (n Note, added bool, err error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return Note{}, false, errors.New("the note is empty")
	}
	if len([]rune(text)) > MaxNoteLength {
		return Note{}, false, errors.New("the note is too long")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.notesLocked()
	for _, have := range list {
		if strings.EqualFold(have.Text, text) {
			return have, false, nil
		}
	}
	if len(list) >= MaxNotes {
		return Note{}, false, ErrNotesFull
	}
	n = Note{ID: noteID(list), Text: text, Made: time.Now(), By: by}
	return n, true, s.write("notes.json", append(list, n))
}

// ForgetNote drops a note; ok is false when there is none with that id.
func (s *Store) ForgetNote(id string) (n Note, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.notesLocked()
	i := slices.IndexFunc(list, func(n Note) bool { return n.ID == id })
	if i < 0 {
		return Note{}, false, nil
	}
	n = list[i]
	return n, true, s.write("notes.json", slices.Delete(list, i, i+1))
}

// noteID is a short id no note of the list has: a model types it back.
func noteID(list []Note) string {
	for {
		raw := make([]byte, 2)
		_, _ = rand.Read(raw)
		id := hex.EncodeToString(raw)
		if !slices.ContainsFunc(list, func(n Note) bool { return n.ID == id }) {
			return id
		}
	}
}
