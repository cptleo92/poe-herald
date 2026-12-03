package main

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/cptleo92/poe-herald/database"
	"github.com/cptleo92/poe-herald/internal/ggg"
	"github.com/robfig/cron/v3"
)

const (
	dailyLeaderboardMax = 20
	// Cron fields: second minute hour day month weekday. Runs at 9:00 in cronTimeZone.
	dailyLeaderboardSchedule = "0 0 9 * * *"
	cronTimeZone             = "America/New_York"

	// maxRateLimitRetries is how many times one character fetch waits out a GGG rate limit.
	maxRateLimitRetries = 5
)

func (app *application) newCron() (*cron.Cron, error) {
	loc, err := time.LoadLocation(cronTimeZone)
	if err != nil {
		return nil, fmt.Errorf("cron time zone: %w", err)
	}
	cr := cron.New(cron.WithSeconds(), cron.WithLocation(loc))

	if _, err := cr.AddFunc(dailyLeaderboardSchedule, app.broadcastDailyLeaderboard); err != nil {
		return nil, fmt.Errorf("cron add daily leaderboard: %w", err)
	}
	return cr, nil
}

// fetchCharacterWithRetry sleeps and retries when GGG rate limits the request.
// Only use it from background jobs: the sleep can be minutes long.
func fetchCharacterWithRetry(client *ggg.Client, name, game string) (*ggg.APICharacterDetailed, error) {
	for attempt := 0; ; attempt++ {
		c, err := client.FetchCharacter(name, game)
		if err == nil {
			return c, nil
		}
		var rl *ggg.RateLimitError
		if !errors.As(err, &rl) || attempt >= maxRateLimitRetries {
			return nil, err
		}
		time.Sleep(rl.RetryAfter)
	}
}

func (app *application) broadcastDailyLeaderboard() {
	configs, err := app.models.GuildConfigs.List()
	if err != nil {
		log.Printf("daily leaderboard: list guilds: %v", err)
		return
	}
	for _, cfg := range configs {
		app.broadcastDailyLeaderboardForGuild(cfg)
	}
}

func (app *application) broadcastDailyLeaderboardForGuild(cfg database.GuildConfig) {
	chars, err := app.models.Characters.ListByGuildID(cfg.ID)
	if err != nil {
		log.Printf("daily leaderboard: list characters guild=%s: %v", cfg.ID, err)
		return
	}

	// Characters that fail to refresh are left out of today's board.
	refreshed := make([]database.Character, 0, len(chars))
	for _, ch := range chars {
		updated, err := app.refreshCharacter(ch)
		if err != nil {
			log.Printf("daily leaderboard: refresh guild=%s char=%s: %v", cfg.ID, ch.Name, err)
			continue
		}
		refreshed = append(refreshed, updated)
	}
	if len(refreshed) == 0 {
		return
	}

	// Highest level first, then most experience, then name.
	slices.SortFunc(refreshed, func(a, b database.Character) int {
		return cmp.Or(
			cmp.Compare(b.Level, a.Level),
			cmp.Compare(b.Experience, a.Experience),
			strings.Compare(a.Name, b.Name),
		)
	})
	top := refreshed[:min(len(refreshed), dailyLeaderboardMax)]

	var b strings.Builder
	b.WriteString("🏆 **Daily leaderboard** — top characters by level")
	for i, c := range top {
		gameTag := ""
		if c.Game == ggg.GamePoe2 {
			gameTag = " (PoE2)"
		}
		fmt.Fprintf(&b, "\n%d. **%s**%s — Lv.%d %s — %s", i+1, c.Name, gameTag, c.Level, c.Class, c.League)
	}

	if _, err := app.session.ChannelMessageSend(cfg.ActiveChannelID, b.String()); err != nil {
		log.Printf("daily leaderboard: send guild=%s: %v", cfg.ID, err)
	}
}

// refreshCharacter pulls current level and experience from GGG and saves them.
func (app *application) refreshCharacter(ch database.Character) (database.Character, error) {
	user, err := app.models.Users.Get(ch.UserID)
	if err != nil {
		return ch, fmt.Errorf("get user %s: %w", ch.UserID, err)
	}

	client := ggg.NewClient(user.OauthAccessToken, app.config.userAgent)
	apiChar, err := fetchCharacterWithRetry(client, ch.Name, ch.Game)
	if err != nil {
		return ch, fmt.Errorf("fetch from GGG: %w", err)
	}

	ch.Realm = apiChar.Realm
	ch.Class = apiChar.Class
	ch.League = apiChar.League
	ch.Level = apiChar.Level
	ch.Experience = apiChar.Experience

	if err := app.models.Characters.UpdateFromGGG(ch); err != nil {
		return ch, fmt.Errorf("save: %w", err)
	}
	return ch, nil
}
