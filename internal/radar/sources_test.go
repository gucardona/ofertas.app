package radar

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// matchCount returns the matches of the topic.
func matchCount(t *testing.T, e *env, topic int64) int {
	t.Helper()
	return count(t, e.db, `SELECT COUNT(*) FROM matches WHERE topic_id = ?`, topic)
}

// TestSourceMatchesOnlyItsFollowers checks that a post is matched against the topics of the people who follow its
// source with the switch on, and nobody else's, and that following the source later rematches the follower's topics
// against its recent deals and pushes them.
func TestSourceMatchesOnlyItsFollowers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "topic-bia")
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	e.setFollow(t, bia, "vrlofertas", -1) // only Ana follows the source
	anaTopic := e.addTopic(t, "TV da Ana", true, false, 0, "oled")
	biaTopic := e.addTopicFor(t, bia, "TV da Bia", true, false, 0, "oled")

	e.run(t)
	if n := matchCount(t, e, anaTopic); n != 1 {
		t.Errorf("Ana's matches = %d, want 1", n)
	}
	if n := matchCount(t, e, biaTopic); n != 0 {
		t.Errorf("Bia's matches = %d, want 0: she does not follow the source", n)
	}
	if got := e.push.topics; !reflect.DeepEqual(got, []string{"topic-ana"}) {
		t.Errorf("push topics = %q, want only Ana's", got)
	}

	e.setFollow(t, bia, "vrlofertas", 1)
	before := len(e.push.topics)
	if err := e.RematchSource(context.Background(), bia, sourceID(t, e, "vrlofertas")); err != nil {
		t.Fatal(err)
	}
	if got := e.push.topics[before:]; !reflect.DeepEqual(got, []string{"topic-bia"}) {
		t.Errorf("pushes of the rematch went to %q, want only Bia: Ana's deal was pushed in the earlier round", got)
	}
	if n := matchCount(t, e, biaTopic); n != 1 {
		t.Errorf("Bia's matches after following = %d, want 1", n)
	}
	if n := matchCount(t, e, anaTopic); n != 1 {
		t.Errorf("Ana's matches after Bia followed = %d, want still 1", n)
	}
	if got := e.push.topics; !reflect.DeepEqual(got, []string{"topic-ana", "topic-bia"}) {
		t.Errorf("push topics = %q, want Bia's push after Ana's", got)
	}
}

// sourceID returns the id of the source with the given handle.
func sourceID(t *testing.T, e *env, handle string) int64 {
	t.Helper()
	return int64(count(t, e.db, `SELECT id FROM sources WHERE handle = ?`, handle))
}

// TestRematchSourceSkipsOtherSourcesAndPausedTopics checks that following a source rematches only deals posted by
// it, and leaves a paused topic alone.
func TestRematchSourceSkipsOtherSourcesAndPausedTopics(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	recent := _now.Add(-time.Hour).Format(timeLayout)
	e.addDeal(t, "k1", "TV LG OLED C6", "vrlofertas", recent)
	e.addDeal(t, "k2", "Monitor OLED", "escolhasegura", recent)
	e.setFollow(t, e.userID, "vrlofertas", 1)
	e.setFollow(t, e.userID, "escolhasegura", 1)
	live := e.addTopic(t, "OLED", false, false, 0, "oled")
	paused := e.addTopic(t, "OLED parado", false, true, 0, "oled")

	if err := e.RematchSource(context.Background(), e.userID, sourceID(t, e, "vrlofertas")); err != nil {
		t.Fatal(err)
	}
	if got := str(t, e.db, `SELECT GROUP_CONCAT(deal_id) FROM matches WHERE topic_id = ?`, live); got != "1" {
		t.Errorf("deals matched = %q, want only deal 1 (the one vrlofertas posted)", got)
	}
	if n := matchCount(t, e, paused); n != 0 {
		t.Errorf("paused topic matches = %d, want 0", n)
	}
}

// TestDealSeenThroughAnotherSourceMatchesWhenAFollowerPostsIt checks that a deal first seen through Ana's source
// becomes a match for Bia when a source Bia follows posts it, and that neither gets the other's source.
func TestDealSeenThroughAnotherSourceMatchesWhenAFollowerPostsIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "")
	e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000), post("2", "TV LG OLED G5", 900000))
	e.addSource(t, "escolhasegura", post("9", "TV LG OLED C6", 700000))
	e.setFollow(t, bia, "vrlofertas", -1)
	e.setFollow(t, e.userID, "escolhasegura", -1)
	e.Resolver = fakeResolver{"https://short.example/1": "https://loja.example/p/1", "https://short.example/9": "https://loja.example/p/1"}
	anaTopic := e.addTopic(t, "TV da Ana", false, false, 0, "oled")
	biaTopic := e.addTopicFor(t, bia, "TV da Bia", false, false, 0, "oled")

	e.run(t)
	if n := count(t, e.db, `SELECT COUNT(*) FROM deals`); n != 2 {
		t.Fatalf("%d deals, want 2 (the C6 posted twice, the G5 once)", n)
	}
	if n := matchCount(t, e, anaTopic); n != 2 {
		t.Errorf("Ana's matches = %d, want 2", n)
	}
	if n := matchCount(t, e, biaTopic); n != 1 {
		t.Errorf("Bia's matches = %d, want only the C6 her source posted", n)
	}
}

// TestFetchOnlySourcesWithAnEnabledFollower checks the fetch loop: a source nobody follows, or whose followers all
// switched it off, is not fetched, and a source two people follow is fetched once.
func TestFetchOnlySourcesWithAnEnabledFollower(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "")
	shared := e.addSource(t, "vrlofertas")
	off := e.addSource(t, "escolhasegura")
	alone := e.addSource(t, "ofertaskabum")
	orphan := e.addSource(t, "achadosdotb")
	e.setFollow(t, e.userID, "escolhasegura", 0)
	e.setFollow(t, bia, "escolhasegura", 0)
	e.setFollow(t, bia, "ofertaskabum", -1)
	e.setFollow(t, e.userID, "achadosdotb", -1)
	e.setFollow(t, bia, "achadosdotb", -1)
	exec(t, e.db, `UPDATE sources SET enabled = 0 WHERE handle = 'ofertaskabum'`) // the old column is not read

	e.run(t)
	for name, c := range map[string]struct{ got, want int }{
		"followed by two": {shared.calls, 1}, "switched off by both": {off.calls, 0},
		"followed by one": {alone.calls, 1}, "followed by nobody": {orphan.calls, 0},
	} {
		if c.got != c.want {
			t.Errorf("%s: fetched %d times, want %d", name, c.got, c.want)
		}
	}
}

// TestSwitchOffKeepsOldMatchesAndMakesNoNewOnes checks that a person who switched a source off keeps the matches it
// made and gets none from its later posts, while a follower with the switch on still gets them.
func TestSwitchOffKeepsOldMatchesAndMakesNoNewOnes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "")
	src := e.addSource(t, "vrlofertas", post("1", "TV LG OLED C6", 700000))
	anaTopic := e.addTopic(t, "TV da Ana", false, false, 0, "oled")
	biaTopic := e.addTopicFor(t, bia, "TV da Bia", false, false, 0, "oled")
	e.run(t)

	e.setFollow(t, e.userID, "vrlofertas", 0)
	src.posts = append(src.posts, post("2", "TV LG OLED G5", 900000))
	e.run(t)
	if n := matchCount(t, e, anaTopic); n != 1 {
		t.Errorf("Ana's matches = %d, want the one made before she switched off and no new one", n)
	}
	if n := matchCount(t, e, biaTopic); n != 2 {
		t.Errorf("Bia's matches = %d, want 2", n)
	}

	e.setFollow(t, e.userID, "vrlofertas", -1) // unfollowing keeps them too
	e.setFollow(t, bia, "vrlofertas", 0)
	e.run(t)
	if n := matchCount(t, e, anaTopic) + matchCount(t, e, biaTopic); n != 3 {
		t.Errorf("matches after everyone left = %d, want the 3 already made", n)
	}
}

// TestRematchOnlyDealsFromFollowedSources checks that editing a topic rematches only deals posted by a source its
// owner follows with the switch on.
func TestRematchOnlyDealsFromFollowedSources(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	recent := _now.Add(-time.Hour).Format(timeLayout)
	e.addDeal(t, "k1", "TV LG OLED C6", "vrlofertas", recent)
	e.addDeal(t, "k2", "TV OLED G5", "escolhasegura", recent)
	e.addDeal(t, "k3", "Monitor OLED", "ofertaskabum", recent)
	e.setFollow(t, e.userID, "vrlofertas", 1)
	e.setFollow(t, e.userID, "escolhasegura", 0) // followed but switched off
	topic := e.addTopic(t, "OLED", false, false, 0, "oled")

	if err := e.Rematch(context.Background(), topic); err != nil {
		t.Fatal(err)
	}
	if got := str(t, e.db, `SELECT GROUP_CONCAT(deal_id) FROM matches WHERE topic_id = ?`, topic); got != "1" {
		t.Errorf("deals matched = %q, want only deal 1", got)
	}
}

// TestRematchSourceForAFollower checks what following a source pushes and to whom: a deal older than 24 hours matches
// but is not pushed, a follower with the switch off gets nothing, and a person with no topics is a quiet no-op.
func TestRematchSourceForAFollower(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bia := e.addUser(t, "Bia", "bia@example.com", "topic-bia")
	cris := e.addUser(t, "Cris", "cris@example.com", "topic-cris")
	dani := e.addUser(t, "Dani", "dani@example.com", "topic-dani")
	e.addSource(t, "vrlofertas")
	e.addDeal(t, "new", "TV LG OLED C6", "vrlofertas", "2026-11-30T12:00:00Z") // 3 hours old
	e.addDeal(t, "old", "TV LG OLED G5", "vrlofertas", "2026-11-29T10:00:00Z") // 29 hours old, inside the 7 days
	biaTopic := e.addTopicFor(t, bia, "TV da Bia", true, false, 0, "oled")
	crisTopic := e.addTopicFor(t, cris, "TV da Cris", true, false, 0, "oled")
	e.setFollow(t, cris, "vrlofertas", 0) // she follows it with the switch off
	id := sourceID(t, e, "vrlofertas")

	for _, user := range []int64{bia, cris, dani} { // Dani has no topics
		if err := e.RematchSource(context.Background(), user, id); err != nil {
			t.Fatalf("RematchSource for user %d: %v", user, err)
		}
	}
	if n := matchCount(t, e, biaTopic); n != 2 {
		t.Errorf("Bia's matches = %d, want both deals, the old one too", n)
	}
	if got := e.push.titles(); !reflect.DeepEqual(got, []string{"TV LG OLED C6 · R$ 7.000,00"}) {
		t.Errorf("pushes = %q, want only the recent deal", got)
	}
	if got := e.push.topics; !reflect.DeepEqual(got, []string{"topic-bia"}) {
		t.Errorf("push topics = %q, want only Bia's", got)
	}
	if n := matchCount(t, e, crisTopic); n != 0 {
		t.Errorf("Cris's matches = %d, want 0 while her switch is off", n)
	}
	if n := count(t, e.db, `SELECT COUNT(*) FROM matches`); n != 2 {
		t.Errorf("%d matches in all, want Bia's 2", n)
	}
}
