package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/naperu/clarin/internal/domain"
	"github.com/naperu/clarin/internal/repository"
	"github.com/naperu/clarin/internal/service"
	"github.com/naperu/clarin/internal/storage"
)

// This subtest shares the opt-in isolated PostgreSQL and MinIO fixtures.
// A single extension makes the size deterministic without requiring a huge
// element corpus. Only PostgreSQL's actual JSONB serialization adds spaces.
func runWhiteboardExpandedSceneIntegration(t *testing.T, db *pgxpool.Pool, server *Server, app *fiber.App,
	accountID, actorID, foreignAccountID, foreignActorID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	boardID := uuid.New()
	path := "/api/whiteboards/" + boardID.String()
	cleanupBoard := func(id uuid.UUID) {
		prefix := storage.PrivateObjectKey(accountID, "whiteboards", id.String()) + "/"
		if _, err := server.storage.DeletePrefix(ctx, prefix); err != nil {
			t.Error("clean scene boundary fixture:", err)
		}
		if objects, err := server.storage.ListPrefix(ctx, prefix); err != nil || len(objects) != 0 {
			t.Errorf("snapshot cleanup: remaining=%d err=%v", len(objects), err)
		}
	}
	defer cleanupBoard(boardID)
	if _, err := db.Exec(ctx, `INSERT INTO whiteboards(id,account_id,name,scene_json,scene_schema_version,editor_version,created_by,updated_by)
		VALUES($1,$2,'QA JSONB boundary',$3::jsonb,'excalidraw',$4,$5,$5)`, boardID, accountID, emptyWhiteboardScene, whiteboardEditorVersion, actorID); err != nil {
		t.Fatal(err)
	}
	const start = `{"appState":{},"elements":[{"id":"a","index":"a0","type":"rectangle","version":1,"versionNonce":7,"x":1000}],"files":{},"source":"clarin","type":"excalidraw","version":2,"future":{"id":9007199254740993,"padding":"`
	const end = `"}}`
	scene := json.RawMessage(bytes.Repeat([]byte("x"), service.MaxWhiteboardSceneBytes))
	copy(scene, start)
	copy(scene[len(scene)-len(end):], end)
	put := performWhiteboardSceneRequest(t, app, http.MethodPut, path+"/scene", fiber.Map{
		"expected_sequence": 0, "operation_id": uuid.New(), "scene": scene, "scene_schema_version": "excalidraw",
	})
	if put.StatusCode != http.StatusOK || put.Result == nil || put.Result.Revision == nil || put.Result.OperationSequence != 1 {
		t.Fatalf("PUT at limit: status=%d", put.StatusCode)
	}
	var expanded int
	if err := db.QueryRow(ctx, `SELECT octet_length(scene_json::text) FROM whiteboards WHERE account_id=$1 AND id=$2`, accountID, boardID).Scan(&expanded); err != nil || expanded <= len(scene) {
		t.Fatalf("JSONB did not expand: wire=%d stored=%d err=%v", len(scene), expanded, err)
	}
	if _, err := server.repos.Whiteboard.GetScene(ctx, foreignAccountID, foreignActorID, boardID, domain.WhiteboardAccessView); err == nil {
		t.Fatal("cross-account scene access allowed")
	}
	link, err := server.repos.Whiteboard.CreateShareLink(ctx, accountID, actorID, boardID, repository.WhiteboardShareLinkInput{
		TokenHash: service.HashWhiteboardSecret(uuid.NewString()), Label: "Reader", AccessLevel: domain.WhiteboardAccessView,
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	guestHash := service.HashWhiteboardSecret(uuid.NewString())
	if _, err := server.repos.Whiteboard.CreateGuestSession(ctx, repository.WhiteboardGuestSessionInput{
		LinkID: link.ID, TokenHash: guestHash, DisplayName: "Guest", ExpiresAt: now.Add(time.Hour), Now: now,
	}); err != nil {
		t.Fatal(err)
	}
	guest, _, err := server.repos.Whiteboard.GetSceneAsGuest(ctx, guestHash, domain.WhiteboardAccessView, now)
	if err != nil || guest.BoardID != boardID || len(guest.Scene) != len(scene) {
		t.Fatalf("guest JSONB read failed: %v", err)
	}
	if _, _, err := server.repos.Whiteboard.GetSceneAsGuest(ctx, guestHash, domain.WhiteboardAccessEdit, now); err == nil {
		t.Fatal("read-only guest received edit access")
	}

	t.Run("numeric expansion rolls back before commit", func(t *testing.T) {
		// The two values occupy four bytes on the wire. JSONB returns 1e-8 as
		// 0.00000001, which no amount of whitespace removal can shrink to fit.
		tooBig := json.RawMessage(bytes.Replace(scene, []byte(`"x":1000`), []byte(`"x":1e-8`), 1))
		if validated, err := service.ValidateWhiteboardScene(tooBig); err != nil || len(validated) != service.MaxWhiteboardSceneBytes {
			t.Fatalf("expected a valid scene at the wire limit: size=%d err=%v", len(validated), err)
		}
		assertRejected := func(action string, result whiteboardSceneRouterResponse) {
			t.Helper()
			if result.StatusCode != http.StatusRequestEntityTooLarge || !bytes.Contains([]byte(result.Body), []byte(`"whiteboard_scene_too_large"`)) {
				t.Fatalf("%s with expanded decimal: status=%d", action, result.StatusCode)
			}
		}
		createID := uuid.New()
		rejectedID, err := service.StableWhiteboardID(accountID, createID)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanupBoard(rejectedID)
		assertRejected("create", performWhiteboardSceneRequest(t, app, http.MethodPost, "/api/whiteboards", fiber.Map{
			"name": "QA expanded decimal", "operation_id": createID, "scene": tooBig, "scene_schema_version": "excalidraw",
		}))
		assertRejected("member PUT", performWhiteboardSceneRequest(t, app, http.MethodPut, path+"/scene", fiber.Map{
			"expected_sequence": 1, "operation_id": uuid.New(), "scene": tooBig, "scene_schema_version": "excalidraw",
		}))

		editorLink, err := server.repos.Whiteboard.CreateShareLink(ctx, accountID, actorID, boardID, repository.WhiteboardShareLinkInput{
			TokenHash: service.HashWhiteboardSecret(uuid.NewString()), Label: "Editor", AccessLevel: domain.WhiteboardAccessEdit,
		})
		if err != nil {
			t.Fatal(err)
		}
		secret := uuid.NewString()
		if _, err := server.repos.Whiteboard.CreateGuestSession(ctx, repository.WhiteboardGuestSessionInput{
			LinkID: editorLink.ID, TokenHash: service.HashWhiteboardSecret(secret), DisplayName: "Editor", Now: now, ExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		guestApp := fiber.New()
		guestApp.Patch("/api/whiteboard-guest/scene", func(c *fiber.Ctx) error {
			c.Request().Header.SetCookie(whiteboardGuestCookieName(editorLink.ID), secret)
			return server.handlePatchWhiteboardGuestScene(c)
		})
		// A small delta can overflow a large canonical scene on its own.
		assertRejected("guest PATCH", performWhiteboardSceneRequest(t, guestApp, http.MethodPatch, "/api/whiteboard-guest/scene?link_id="+editorLink.ID.String(), fiber.Map{
			"expected_sequence": 1, "operation_id": uuid.New(), "scene": emptyWhiteboardScene, "scene_schema_version": "excalidraw",
			"patch": fiber.Map{"elements": []json.RawMessage{json.RawMessage(`{"id":"a","index":"a0","type":"rectangle","version":2,"versionNonce":7,"x":1e-8}`)}},
		}))
		var unchanged bool
		if err := db.QueryRow(ctx, `SELECT scene_sequence=1
			AND NOT EXISTS(SELECT 1 FROM whiteboards WHERE account_id=$1 AND id=$3)
			AND (SELECT count(*) FROM whiteboard_operations WHERE account_id=$1 AND board_id=$2)=1
			AND (SELECT count(*) FROM whiteboard_revisions WHERE account_id=$1 AND board_id=$2)=1
			FROM whiteboards WHERE account_id=$1 AND id=$2`, accountID, boardID, rejectedID).Scan(&unchanged); err != nil || !unchanged {
			t.Fatalf("failed numeric expansion advanced the board, created a board or wrote history: %v", err)
		}
	})

	t.Run("duplicate expanded source", func(t *testing.T) {
		operationID := uuid.New()
		copyID, err := service.StableWhiteboardID(accountID, operationID)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanupBoard(copyID)
		duplicate := performWhiteboardSceneRequest(t, app, http.MethodPost, path+"/duplicate", fiber.Map{"operation_id": operationID})
		if duplicate.StatusCode != http.StatusCreated {
			t.Fatalf("duplicate expanded JSONB: status=%d", duplicate.StatusCode)
		}
		copyScene, err := server.repos.Whiteboard.GetScene(ctx, accountID, actorID, copyID, domain.WhiteboardAccessView)
		if err != nil || copyScene.Sequence != 0 || !bytes.Equal(copyScene.Scene, guest.Scene) {
			t.Fatalf("source changed or duplicate lost canonical content: %v", err)
		}
	})

	// Same-size edit, lost ACK, conflicting operation reuse, then growth by
	// one byte during reconciliation against the latest database state.
	scene[bytes.Index(scene, []byte(`"version":1`))+len(`"version":`)] = '2'
	element := fiber.Map{"id": "a", "index": "a0", "type": "rectangle", "version": 2, "versionNonce": 7, "x": 1000}
	body := fiber.Map{"expected_sequence": 1, "operation_id": uuid.New(), "scene": scene,
		"patch": fiber.Map{"elements": []fiber.Map{element}}, "scene_schema_version": "excalidraw"}
	for _, replay := range []bool{false, true} {
		patch := performWhiteboardSceneRequest(t, app, http.MethodPatch, path+"/scene", body)
		if patch.StatusCode != http.StatusOK || patch.Result == nil || patch.Result.OperationSequence != 2 || patch.Result.Idempotent != replay {
			t.Fatalf("PATCH replay=%v status=%d", replay, patch.StatusCode)
		}
	}
	element["version"] = 10
	if conflict := performWhiteboardSceneRequest(t, app, http.MethodPatch, path+"/scene", body); conflict.StatusCode != http.StatusConflict {
		t.Fatalf("conflicting operation status=%d", conflict.StatusCode)
	}
	body["operation_id"], body["expected_sequence"] = uuid.New(), 2
	tooLarge := performWhiteboardSceneRequest(t, app, http.MethodPatch, path+"/scene", body)
	if tooLarge.StatusCode != http.StatusRequestEntityTooLarge || !bytes.Contains([]byte(tooLarge.Body), []byte(`"whiteboard_scene_too_large"`)) {
		t.Fatalf("oversized result status=%d", tooLarge.StatusCode)
	}
	operationID := uuid.New()
	saved := performWhiteboardSceneRequest(t, app, http.MethodPost, path+"/revisions", fiber.Map{
		"expected_sequence": 2, "operation_id": operationID,
	})
	if saved.StatusCode != http.StatusCreated || saved.Result == nil || saved.Result.OperationSequence != 3 {
		t.Fatalf("manual snapshot from expanded JSONB: status=%d", saved.StatusCode)
	}
	revision, err := server.repos.Whiteboard.GetRevisionByOperation(ctx, accountID, actorID, boardID, operationID)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := server.storage.GetFile(ctx, revision.SnapshotObjectKey)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := service.DecodeWhiteboardSnapshot(compressed, revision.SnapshotContentHash)
	if err != nil || len(decoded) != len(scene) {
		t.Fatalf("snapshot verification: bytes=%d err=%v", len(decoded), err)
	}
	var document struct {
		Elements []struct {
			ID      string
			Version int
		}
		Future struct{ ID int64 }
	}
	if err := json.Unmarshal(decoded, &document); err != nil || len(document.Elements) != 1 ||
		document.Elements[0].ID != "a" || document.Elements[0].Version != 2 || document.Future.ID != 9007199254740993 {
		t.Fatalf("snapshot lost edit or metadata: data=%+v err=%v", document, err)
	}
	t.Logf("JSONB roundtrip: canonical=%d expanded=%d revision=%d", len(decoded), expanded, revision.Sequence)
}
