package feature_test

import (
	"fmt"
	"testing"

	"app/actions"
	"app/models"
	"app/tests"
)

func TestTheRolloutPagesShowOnlyTheTeamsRollouts(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	otherTeam, stranger := newTeam(t, ctx)

	start := func(team models.Team, fleet string) models.Rollout {
		waves, err := actions.ValidateWaves([]actions.WaveSpec{{Rest: true, Checks: []string{"came_back"}}})
		if err != nil {
			t.Fatal(err)
		}
		rollout, err := actions.CreateRollout(ctx, team.ID, newRelease(t, ctx, team, "2.0.0", fleet), fleet, waves, "tester")
		if err != nil {
			t.Fatal(err)
		}
		return rollout
	}
	ours := start(team, "home")
	theirs := start(otherTeam, "lab")

	client.Get("/rollouts").AssertRedirect("/login")

	page := extractInertiaPage(t, client.ActingAs(&owner).Get("/rollouts").AssertOK().Body)
	if page.Component != "Rollouts" {
		t.Fatalf("expected Inertia component Rollouts, got %q", page.Component)
	}
	listed, _ := page.Props["rollouts"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["uid"] != ours.UID {
		t.Fatalf("expected only the team's rollout, got %+v", listed)
	}
	if first := listed[0].(map[string]any); first["release_version"] != "2.0.0" || first["waves"] == nil {
		t.Fatalf("expected the rollout with its release and waves, got %+v", first)
	}

	show := extractInertiaPage(t, client.ActingAs(&owner).Get(fmt.Sprintf("/rollouts/%d", ours.ID)).AssertOK().Body)
	if show.Component != "RolloutShow" {
		t.Fatalf("expected Inertia component RolloutShow, got %q", show.Component)
	}

	client.ActingAs(&owner).Get(fmt.Sprintf("/rollouts/%d", theirs.ID)).AssertNotFound()
	client.ActingAs(&stranger).Get(fmt.Sprintf("/rollouts/%d", ours.ID)).AssertNotFound()
}
