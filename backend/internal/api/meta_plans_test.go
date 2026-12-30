package api

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/naperu/clarin/internal/repository"
)

func TestMetaPlanSelections(t *testing.T) {
	item := repository.MetaPlanItem{ID: uuid.New(), Revision: 1}
	good := repository.MetaPlanChange{ID: uuid.New(), Action: "create", MetaPlanBrief: repository.MetaPlanBrief{Name: "  Lanzamiento  ", Goal: "Reservas"}, Items: []repository.MetaPlanItem{item}}
	if !validPlanChange(&good) || good.Name != "Lanzamiento" {
		t.Fatal("could not save a private plan")
	}
	for _, f := range []func(*repository.MetaPlanChange){
		func(c *repository.MetaPlanChange) { c.ID = uuid.Nil },
		func(c *repository.MetaPlanChange) { c.Name = "  " },
		func(c *repository.MetaPlanChange) { c.Name = "A\nB" },
		func(c *repository.MetaPlanChange) { c.Goal = "access_token=example-placeholder" },
		func(c *repository.MetaPlanChange) { c.Name = strings.Repeat("á", 121) },
		func(c *repository.MetaPlanChange) { c.Action = "launch" },
		func(c *repository.MetaPlanChange) { c.Action = "add"; c.Revision = 1 },
		func(c *repository.MetaPlanChange) { c.Revision = 1 },
		func(c *repository.MetaPlanChange) { c.Items = nil },
		func(c *repository.MetaPlanChange) { c.Items = []repository.MetaPlanItem{item, item} },
		func(c *repository.MetaPlanChange) { c.Items = []repository.MetaPlanItem{{ID: item.ID}} },
		func(c *repository.MetaPlanChange) { c.Items = make([]repository.MetaPlanItem, 101) },
		func(c *repository.MetaPlanChange) { c.Action = "delete"; c.Name = ""; c.Goal = ""; c.Revision = 1 },
	} {
		bad := good
		f(&bad)
		if validPlanChange(&bad) {
			t.Errorf("accepted an invalid %s", bad.Action)
		}
	}
}

func checkMetaPlanGrouping(t *testing.T, store repository.MetaStore, call func(repository.MetaActor, string, any, int) map[string]any,
	actor, alt, peer repository.MetaActor, adID, postID uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	ad, e := store.Operation(ctx, actor, adID)
	if e != nil || ad.State != "completed" {
		t.Fatal("missing completed ad", ad.State, e)
	}
	post, e := store.Operation(ctx, actor, postID)
	if e != nil || post.State != "scheduled" {
		t.Fatal("missing scheduled post", post.State, e)
	}
	postItem := repository.MetaPlanItem{ID: post.ID, Revision: post.Revision}
	adItem := repository.MetaPlanItem{ID: ad.ID, Revision: ad.Revision}
	id := uuid.New()
	path := "/plans/" + id.String()
	change := repository.MetaPlanChange{Action: "create", ID: id, MetaPlanBrief: repository.MetaPlanBrief{Name: "Una iniciativa privada", Goal: "Duplicar las visitas"}, Items: []repository.MetaPlanItem{postItem, adItem}}
	// No partial change with an invalid ID, stale item or foreign actor.
	bad := change
	bad.Items = append(bad.Items, repository.MetaPlanItem{ID: uuid.New(), Revision: 1})
	call(actor, "/plans", bad, 409)
	bad.Items = []repository.MetaPlanItem{adItem, {ID: post.ID, Revision: post.Revision + 1}}
	call(actor, "/plans", bad, 409)
	call(actor, path, nil, 404)
	call(peer, "/plans", change, 409)
	call(alt, "/plans", change, 409)
	call(actor, "/plans", change, 200)
	call(actor, "/plans", change, 409)
	var sealed []byte
	if err := store.DB.QueryRow(ctx, "SELECT brief FROM meta_studio_plans WHERE account_id=$1 AND user_id=$2 AND id=$3", actor.Account, actor.User, id).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte(change.Name)) {
		t.Fatal("unprotected brief", err)
	}
	if _, err := store.Open(peer, "plan", id, sealed); err == nil {
		t.Fatal("wrong actor could open a private plan")
	}
	for _, other := range []repository.MetaActor{peer, alt} {
		call(other, path, nil, 404)
		if len(call(other, "/plans", nil, 200)["plans"].([]any)) != 0 {
			t.Fatal("plan visible outside scope")
		}
	}
	call(actor, path+"?id="+id.String(), nil, 400)
	call(actor, "/plans?before=invalid", nil, 400)
	page := call(actor, path, nil, 200)
	plan := page["plan"].(map[string]any)
	if len(page["operations"].([]any)) != 2 || plan["name"] != change.Name || plan["goal"] != change.Goal || plan["social"] != float64(1) || plan["completed"] != float64(1) || plan["scheduled"] != float64(1) || plan["next"] == nil {
		t.Fatal("missing plan summary")
	}
	if len(call(actor, "/plans", nil, 200)["plans"].([]any)) != 1 {
		t.Fatal("plan list")
	}
	// The same post can never be claimed by two campaigns.
	duplicate := change
	duplicate.ID = uuid.New()
	call(actor, "/plans", duplicate, 409)
	call(actor, "/plans", fiber.Map{"id": id, "revision": 1, "action": "delete"}, 409)
	call(actor, "/plans", fiber.Map{"id": id, "revision": 1, "action": "remove", "items": change.Items}, 200)
	call(actor, "/plans", fiber.Map{"id": id, "revision": 1, "action": "edit", "name": "Desactualizado"}, 409)
	call(actor, "/plans", fiber.Map{"id": id, "revision": 2, "action": "edit", "name": "Corregido"}, 200)
	call(actor, "/plans", fiber.Map{"id": id, "revision": 3, "action": "delete"}, 200)
	call(actor, path, nil, 404)
	// Two competing groupings lock in a stable order. Exactly one wins.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Go(func() {
			local := change
			local.ID = uuid.New()
			local.Name = fmt.Sprint("Plan ", i+1)
			local.Items = []repository.MetaPlanItem{postItem}
			errs <- store.ChangePlan(ctx, actor, local)
		})
	}
	wg.Wait()
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), repository.ErrMetaConflict) {
		t.Fatal("concurrent assignment", first, second)
	}
	groups, err := store.Plans(ctx, actor, 5, metaFuture, uuid.Nil)
	if err != nil || len(groups) != 1 || groups[0].Total != 1 {
		t.Fatal("partial grouping", err)
	}
	call(actor, "/plans", fiber.Map{"id": groups[0].ID, "revision": 1, "action": "add", "items": []repository.MetaPlanItem{adItem}}, 200)
	after, e := store.Operation(ctx, actor, post.ID)
	if e != nil || after.PlanID == nil || *after.PlanID != groups[0].ID || after.Revision != post.Revision || after.State != post.State || !after.Updated.Equal(post.Updated) || !bytes.Equal(after.Content, post.Content) {
		t.Fatal("grouping changed a scheduled publication", e)
	}
	_, one, err := store.PlanPage(ctx, actor, groups[0].ID, 1, metaFuture, uuid.Nil)
	if err != nil || len(one) != 1 {
		t.Fatal("plan page one", err)
	}
	_, two, err := store.PlanPage(ctx, actor, groups[0].ID, 1, one[0].Updated, one[0].ID)
	if err != nil || len(two) != 1 || one[0].ID == two[0].ID {
		t.Fatal("plan cursor", err)
	}
}
