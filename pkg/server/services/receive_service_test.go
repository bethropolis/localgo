package services

import (
	"sync"
	"testing"
	"time"

	"github.com/bethropolis/localgo/pkg/model"
)

func TestReceiveService_CreateSession(t *testing.T) {
	svc := NewReceiveService()

	sender := model.DeviceInfo{
		Alias:       "TestSender",
		IP:          "192.168.1.100",
		Port:        53317,
		Fingerprint: "abc123",
	}

	files := map[string]model.FileDto{
		"file1": {
			ID:       "file1",
			FileName: "test.txt",
			Size:     1024,
		},
	}

	session, err := svc.CreateSession(sender, files)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if session.SessionID == "" {
		t.Error("Expected non-empty session ID")
	}

	if len(session.Files) != 1 {
		t.Errorf("Expected 1 file, got %d", len(session.Files))
	}

	for fileID, file := range session.Files {
		if file.Token == "" {
			t.Errorf("Expected non-empty token for file %s", fileID)
		}
	}
}

func TestReceiveService_CreateSession_BlocksConcurrent(t *testing.T) {
	svc := NewReceiveService()

	sender := model.DeviceInfo{
		Alias: "TestSender",
		IP:    "192.168.1.100",
		Port:  53317,
	}

	files := map[string]model.FileDto{
		"file1": {ID: "file1", FileName: "test.txt", Size: 1024},
	}

	first, err := svc.CreateSession(sender, files)
	if err != nil {
		t.Fatalf("First CreateSession should succeed: %v", err)
	}
	if first == nil {
		t.Fatal("Expected non-nil session")
	}

	second, err := svc.CreateSession(sender, files)
	if err == nil {
		t.Error("Expected error for second concurrent session, got nil")
	}
	if second != nil {
		t.Error("Expected nil session for blocked concurrent session")
	}
}

func TestReceiveService_GetSession(t *testing.T) {
	svc := NewReceiveService()

	session := svc.GetSession()
	if session != nil {
		t.Error("Expected nil session initially")
	}

	sender := model.DeviceInfo{Alias: "TestSender"}
	files := map[string]model.FileDto{"file1": {ID: "file1", FileName: "test.txt"}}

	createdSession, _ := svc.CreateSession(sender, files)
	retrievedSession := svc.GetSession()

	if retrievedSession.SessionID != createdSession.SessionID {
		t.Errorf("Expected session ID %s, got %s", createdSession.SessionID, retrievedSession.SessionID)
	}
}

func TestReceiveService_GetSessionByID(t *testing.T) {
	svc := NewReceiveService()

	sender := model.DeviceInfo{Alias: "TestSender"}
	files := map[string]model.FileDto{"file1": {ID: "file1", FileName: "test.txt"}}

	createdSession, _ := svc.CreateSession(sender, files)

	retrievedSession := svc.GetSessionByID(createdSession.SessionID)
	if retrievedSession == nil {
		t.Fatal("Expected to find session by ID")
	}

	notFoundSession := svc.GetSessionByID("nonexistent")
	if notFoundSession != nil {
		t.Error("Expected nil for nonexistent session ID")
	}
}

func TestReceiveService_CloseSession(t *testing.T) {
	svc := NewReceiveService()

	sender := model.DeviceInfo{Alias: "TestSender"}
	files := map[string]model.FileDto{"file1": {ID: "file1", FileName: "test.txt"}}

	session, _ := svc.CreateSession(sender, files)
	svc.CloseSession(session.SessionID)

	closed := svc.GetSessionByID(session.SessionID)
	if closed != nil {
		t.Error("Expected nil session after closing")
	}
}

func TestReceiveService_ClaimFile_Success(t *testing.T) {
	svc := NewReceiveService()
	sender := model.DeviceInfo{Alias: "Alice", IP: "192.168.1.10"}
	files := map[string]model.FileDto{
		"f1": {ID: "f1", FileName: "doc.txt", Size: 100},
	}
	session, _ := svc.CreateSession(sender, files)

	dto, gotSender, err := svc.ClaimFile(session.SessionID, "f1", session.Files["f1"].Token, "192.168.1.10")
	if err != nil {
		t.Fatalf("ClaimFile failed: %v", err)
	}
	if dto.FileName != "doc.txt" {
		t.Errorf("expected doc.txt, got %s", dto.FileName)
	}
	if gotSender.Alias != "Alice" {
		t.Errorf("expected Alice, got %s", gotSender.Alias)
	}

	// Second claim should fail
	_, _, err = svc.ClaimFile(session.SessionID, "f1", session.Files["f1"].Token, "192.168.1.10")
	if err != ErrAlreadyUploading {
		t.Errorf("expected ErrAlreadyUploading, got %v", err)
	}
}

func TestReceiveService_ClaimFile_Errors(t *testing.T) {
	svc := NewReceiveService()
	sender := model.DeviceInfo{Alias: "Alice", IP: "192.168.1.10"}
	files := map[string]model.FileDto{
		"f1": {ID: "f1", FileName: "doc.txt", Size: 100},
	}
	session, _ := svc.CreateSession(sender, files)

	tests := []struct {
		name      string
		sessionID string
		fileID    string
		token     string
		senderIP  string
		wantErr   error
	}{
		{"invalid session", "nonexistent", "f1", "x", "192.168.1.10", ErrSessionNotFound},
		{"invalid file", session.SessionID, "bad", "x", "192.168.1.10", ErrInvalidFileToken},
		{"ip mismatch", session.SessionID, "f1", session.Files["f1"].Token, "192.168.1.99", ErrIPMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := svc.ClaimFile(tt.sessionID, tt.fileID, tt.token, tt.senderIP)
			if err != tt.wantErr {
				t.Errorf("got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestReceiveService_ClaimFile_Concurrent(t *testing.T) {
	svc := NewReceiveService()
	sender := model.DeviceInfo{Alias: "Bob", IP: "10.0.0.1"}
	files := map[string]model.FileDto{
		"f1": {ID: "f1", FileName: "shared.txt", Size: 50},
	}
	session, _ := svc.CreateSession(sender, files)

	// Evaluate args before goroutines to avoid data race
	// on the shared session's Files map.
	sid := session.SessionID
	token := session.Files["f1"].Token

	var wg sync.WaitGroup
	results := make(chan error, 2)

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := svc.ClaimFile(sid, "f1", token, "10.0.0.1")
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	successCount := 0
	for err := range results {
		if err == nil {
			successCount++
		} else if err != ErrAlreadyUploading {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if successCount != 1 {
		t.Errorf("expected exactly 1 success, got %d", successCount)
	}
}

func TestReceiveService_CompleteFile(t *testing.T) {
	svc := NewReceiveService()
	sender := model.DeviceInfo{Alias: "Alice", IP: "192.168.1.10"}
	files := map[string]model.FileDto{
		"f1": {ID: "f1", FileName: "doc.txt", Size: 100},
	}
	session, _ := svc.CreateSession(sender, files)

	svc.CompleteFile(session.SessionID, "f1")

	// File should be gone
	up := svc.GetSessionByID(session.SessionID)
	if up != nil {
		t.Error("expected session to be removed after completing the last file")
	}
}

func TestReceiveService_RemoveFileFromSession(t *testing.T) {
	svc := NewReceiveService()

	sender := model.DeviceInfo{Alias: "TestSender"}
	files := map[string]model.FileDto{
		"file1": {ID: "file1", FileName: "test1.txt"},
		"file2": {ID: "file2", FileName: "test2.txt"},
	}

	session, _ := svc.CreateSession(sender, files)
	svc.RemoveFileFromSession(session.SessionID, "file1")

	updatedSession := svc.GetSession()
	if len(updatedSession.Files) != 1 {
		t.Errorf("Expected 1 file remaining, got %d", len(updatedSession.Files))
	}

	svc.RemoveFileFromSession(session.SessionID, "file2")
	updatedSession = svc.GetSession()
	if updatedSession != nil {
		t.Error("Expected session to be nil after removing all files")
	}
}

// newIdleTestSession creates a service with one two-file session and returns
// the service, the session ID and the token for each file.
func newIdleTestSession(t *testing.T) (*ReceiveService, string, map[string]string) {
	t.Helper()
	svc := NewReceiveService()
	t.Cleanup(svc.Close)
	sender := model.DeviceInfo{Alias: "Phone", IP: "192.168.1.20"}
	files := map[string]model.FileDto{
		"f1": {ID: "f1", FileName: "a.mov", Size: 100},
		"f2": {ID: "f2", FileName: "b.mov", Size: 100},
	}
	session, err := svc.CreateSession(sender, files)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	tokens := map[string]string{}
	for id, f := range session.Files {
		tokens[id] = f.Token
	}
	return svc, session.SessionID, tokens
}

func TestReceiveService_ExpireIdleSessions_ExpiresIdleSession(t *testing.T) {
	svc, sessionID, _ := newIdleTestSession(t)

	svc.expireIdleSessions(time.Now().Add(sessionIdleTimeout - time.Second))
	if svc.GetSessionByID(sessionID) == nil {
		t.Fatal("session expired before the idle timeout elapsed")
	}

	svc.expireIdleSessions(time.Now().Add(sessionIdleTimeout + time.Second))
	if svc.GetSessionByID(sessionID) != nil {
		t.Fatal("expected idle session to be expired")
	}
}

// A batch that keeps transferring must not be cut off just because the
// session was created more than sessionIdleTimeout ago.
func TestReceiveService_ExpireIdleSessions_KeepsActiveLongSession(t *testing.T) {
	svc, sessionID, tokens := newIdleTestSession(t)

	// Pretend the session was created long ago.
	svc.sessionMutex.Lock()
	svc.sessions[sessionID].CreatedAt = time.Now().Add(-2 * sessionIdleTimeout)
	svc.sessions[sessionID].LastActivity = time.Now().Add(-2 * sessionIdleTimeout)
	svc.sessionMutex.Unlock()

	// Recent activity: the first file finishes now.
	if _, _, err := svc.ClaimFile(sessionID, "f1", tokens["f1"], "192.168.1.20"); err != nil {
		t.Fatalf("ClaimFile failed: %v", err)
	}
	svc.CompleteFile(sessionID, "f1")

	svc.expireIdleSessions(time.Now())
	if svc.GetSessionByID(sessionID) == nil {
		t.Fatal("session with recent activity was expired based on its creation time")
	}

	// The remaining file can still be claimed.
	if _, _, err := svc.ClaimFile(sessionID, "f2", tokens["f2"], "192.168.1.20"); err != nil {
		t.Fatalf("ClaimFile after long session failed: %v", err)
	}
}

// A single file that takes longer than sessionIdleTimeout to upload must not
// have its session removed underneath it.
func TestReceiveService_ExpireIdleSessions_KeepsSessionWithUploadInProgress(t *testing.T) {
	svc, sessionID, tokens := newIdleTestSession(t)

	if _, _, err := svc.ClaimFile(sessionID, "f1", tokens["f1"], "192.168.1.20"); err != nil {
		t.Fatalf("ClaimFile failed: %v", err)
	}

	svc.expireIdleSessions(time.Now().Add(2 * sessionIdleTimeout))
	if svc.GetSessionByID(sessionID) == nil {
		t.Fatal("session with an upload in progress was expired")
	}

	// Once the upload fails and nothing else happens, the session expires.
	svc.FailFile(sessionID, "f1")
	svc.expireIdleSessions(time.Now().Add(sessionIdleTimeout + time.Second))
	if svc.GetSessionByID(sessionID) != nil {
		t.Fatal("expected session to expire once idle with no upload in progress")
	}
}
