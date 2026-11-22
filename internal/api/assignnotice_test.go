package api

import (
	"testing"
	"time"

	"todone-web-api/internal/hlc"
	"todone-web-api/internal/merge"
	"todone-web-api/internal/store"
)

// assignEnv: Sam owns "Chores" and shares it with Kim and Lee (editors); Kim and Lee have a device each.
func assignEnv(t *testing.T) (e *env, spy *spySender, sam, kim, lee *person, list string) {
	e, spy = pushEnv(t)
	sam, kim, lee = e.signIn("sam"), e.signIn("kim"), e.signIn("lee")
	subscribe(t, sam) // so a notice sent to the person making the change would show up
	subscribe(t, kim)
	subscribe(t, lee)
	list = sam.newList("Chores")
	sam.share(list, kim, "editor")
	sam.share(list, lee, "editor")
	waitForPayloads(spy, 2) // the two share notices
	spy.mu.Lock()
	spy.sent, spy.payloads = nil, nil
	spy.mu.Unlock()
	return
}

func TestGivingSomeoneATaskNotifiesThem(t *testing.T) {
	_, spy, sam, kim, _, list := assignEnv(t)
	task := sam.addTask(list, "Dishes")
	if res := sam.push(sam.change("task", task, "assignee", kim.user.ID)); !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if !waitForPayloads(spy, 1) {
		t.Fatal("not notified")
	}
	p := spy.payloads[0]
	if p.Title != "Sam gave you a task" || p.Body != "“Dishes” · Chores" || p.URL != "/#/l/"+list+"/t/"+task || p.Tag != "assigned-"+task {
		t.Fatalf("payload %+v", p)
	}
	if spy.sent[0].UserID != kim.user.ID {
		t.Fatal("sent to the wrong person")
	}
}

func TestOnlyANewAssignmentToSomeoneElseIsAnnounced(t *testing.T) {
	_, spy, sam, kim, lee, list := assignEnv(t)
	task := sam.addTask(list, "Dishes")

	// To myself, and clearing it: nothing.
	sam.push(sam.change("task", task, "assignee", sam.user.ID))
	sam.push(sam.change("task", task, "assignee", nil))
	quiet(spy)
	if len(spy.payloads) != 0 {
		t.Fatalf("announced something that was not a hand-over: %+v", spy.payloads)
	}
	// To Kim: announced. The same again: not.
	sam.push(sam.change("task", task, "assignee", kim.user.ID))
	waitForPayloads(spy, 1)
	sam.push(sam.change("task", task, "assignee", kim.user.ID))
	quiet(spy)
	if len(spy.payloads) != 1 {
		t.Fatalf("a repeat of the same assignment was announced again: %+v", spy.payloads)
	}
	// Kim hands it to Lee: Lee hears, naming Kim. Lee gives it to Kim: Kim hears.
	kim.push(kim.change("task", task, "assignee", lee.user.ID))
	waitForPayloads(spy, 2)
	if spy.payloads[1].Title != "Kim gave you a task" || spy.sent[1].UserID != lee.user.ID {
		t.Fatalf("%+v / %+v", spy.payloads[1], spy.sent[1])
	}
}

func TestATaskCreatedWithSomeoneAlreadyOnItIsAnnounced(t *testing.T) {
	_, spy, sam, kim, _, list := assignEnv(t)
	id := newID()
	res := sam.push(sam.change("task", id, "list_id", list, "parent_id", nil, "title", "Bins", "position", "V", "assignee", kim.user.ID))
	if !res[0].OK {
		t.Fatal(res[0].Error)
	}
	if !waitForPayloads(spy, 1) || spy.payloads[0].Body != "“Bins” · Chores" {
		t.Fatalf("%+v", spy.payloads)
	}
}

func TestSeveralAtOnceAreOneMessagePerPerson(t *testing.T) {
	_, spy, sam, kim, lee, list := assignEnv(t)
	var cs []merge.Change
	for _, title := range []string{"A", "B", "C", "D", "E"} {
		id := sam.addTask(list, title)
		cs = append(cs, sam.change("task", id, "assignee", kim.user.ID))
	}
	spare := sam.addTask(list, "Spare")
	cs = append(cs, sam.change("task", spare, "assignee", lee.user.ID))
	for _, r := range sam.push(cs...) {
		if !r.OK {
			t.Fatal(r.Error)
		}
	}
	if !waitForPayloads(spy, 2) {
		t.Fatal("expected one message each for Kim and Lee")
	}
	quiet(spy)
	if len(spy.payloads) != 2 {
		t.Fatalf("expected two messages, got %d: %+v", len(spy.payloads), spy.payloads)
	}
	byUser := map[string]string{}
	for i, s := range spy.sent {
		byUser[s.UserID] = spy.payloads[i].Title
	}
	if byUser[kim.user.ID] != "Sam gave you 5 tasks" || byUser[lee.user.ID] != "Sam gave you a task" {
		t.Fatalf("%v", byUser)
	}
	for i, s := range spy.sent {
		if s.UserID == kim.user.ID && (spy.payloads[i].Body != "A · B · C and 2 more" || spy.payloads[i].URL != "/#/l/"+list) {
			t.Fatalf("%+v", spy.payloads[i])
		}
	}
}

func TestAnOlderAssignmentThatLosesTheMergeIsNotAnnounced(t *testing.T) {
	_, spy, sam, kim, lee, list := assignEnv(t)
	task := sam.addTask(list, "Dishes")
	// Lee's device made an edit a while ago and sends it late: Sam's newer assignment to Kim already won.
	old := lee.change("task", task, "assignee", lee.user.ID)
	sam.push(sam.change("task", task, "assignee", kim.user.ID))
	waitForPayloads(spy, 1)
	oldClock, _ := hlc.New("old")
	old.Fields["assignee"] = merge.FieldState{Value: jv(kim.user.ID), Stamp: oldClock.Now()}
	lee.push(old)
	quiet(spy)
	if len(spy.payloads) != 1 {
		t.Fatalf("an edit that lost the merge was announced: %+v", spy.payloads)
	}
}

func TestNoAssignmentNoticeWhenOffOrQuietOrNoDevice(t *testing.T) {
	e, spy, sam, kim, lee, list := assignEnv(t)
	if r := kim.do("PUT", "/api/settings", map[string]any{"pushEnabled": false, "snoozeMinutes": 10}); r.code != 200 {
		t.Fatal(r.code, r.body)
	}
	now := time.Now().UTC()
	win := map[string]any{"pushEnabled": true, "snoozeMinutes": 10, "tz": "UTC", "quietStart": now.Add(-2 * time.Hour).Format("15:04"), "quietEnd": now.Add(2 * time.Hour).Format("15:04")}
	if r := lee.do("PUT", "/api/settings", win); r.code != 200 {
		t.Fatal(r.code, r.body)
	}
	nodev := e.signIn("nodev")
	sam.share(list, nodev, "editor")
	t1, t2, t3 := sam.addTask(list, "One"), sam.addTask(list, "Two"), sam.addTask(list, "Three")
	sam.push(sam.change("task", t1, "assignee", kim.user.ID), sam.change("task", t2, "assignee", lee.user.ID), sam.change("task", t3, "assignee", nodev.user.ID))
	quiet(spy)
	if len(spy.payloads) != 0 {
		t.Fatalf("notified someone who should not have been: %+v", spy.payloads)
	}
}

func TestAssigningNeverFailsBecauseOfThePush(t *testing.T) {
	_, spy, sam, kim, _, list := assignEnv(t)
	spy.state = 503
	task := sam.addTask(list, "Dishes")
	if res := sam.push(sam.change("task", task, "assignee", kim.user.ID)); !res[0].OK {
		t.Fatal(res[0].Error)
	}
	// A server with no push set up: nothing to send, and nothing breaks.
	e2 := newEnv(t)
	e2.srv.notifyAssigned([]store.Assignment{{ListID: list, TaskID: task, Title: "Dishes", AssigneeID: kim.user.ID, ByID: sam.user.ID}})
}
