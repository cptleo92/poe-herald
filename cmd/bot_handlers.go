package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/cptleo92/poe-herald/database"
	"github.com/cptleo92/poe-herald/internal/ggg"
)

const (
	// maxSelectOptions is Discord's limit for options in one select menu.
	maxSelectOptions = 25
	// maxLinkedCharacters is how many characters one user may track.
	maxLinkedCharacters = 2
)

// linkedUser loads the linked account of whoever triggered the interaction.
// When it returns false it has already replied to the user.
func (app *application) linkedUser(s *discordgo.Session, i *discordgo.InteractionCreate) (database.User, bool) {
	user, err := app.models.Users.Get(interactionUser(i).ID)
	if errors.Is(err, database.ErrNotFound) {
		respondEphemeral(s, i, "You haven't linked your account yet. Use `/link-account` first.")
		return database.User{}, false
	}
	if err != nil {
		log.Println("get linked user:", err)
		respondEphemeral(s, i, "Something went wrong! Try again later.")
		return database.User{}, false
	}
	return user, true
}

// handleLinkCharacterSelect runs when the user picks a character from the /link-character menu.
func (app *application) handleLinkCharacterSelect(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.MessageComponentData()
	if len(data.Values) == 0 {
		return
	}
	selected := data.Values[0]
	game, name := ggg.ParseGamePrefixedName(selected)

	user, ok := app.linkedUser(s, i)
	if !ok {
		return
	}

	existing, err := app.models.Characters.ListByUserID(user.ID)
	if err != nil {
		log.Println("link-character list existing:", err)
		respondEphemeral(s, i, "Something went wrong while checking your linked characters! Try again later.")
		return
	}
	for _, c := range existing {
		if c.Name == name && c.Game == game {
			respondEphemeral(s, i, "That character is already linked to your account.")
			return
		}
	}
	if len(existing) >= maxLinkedCharacters {
		app.sendSwapMenu(s, i, existing, selected)
		return
	}

	if !deferUpdate(s, i) {
		return
	}
	char, err := app.fetchCharacterToLink(user, i.GuildID, game, name)
	if err != nil {
		log.Println("link-character fetch:", err)
		followupEphemeral(s, i, gggErrorMessage(err))
		return
	}

	if err := app.models.Characters.Insert(char); err != nil {
		if database.IsDuplicate(err) {
			followupEphemeral(s, i, "That character is already linked to your account.")
			return
		}
		log.Println("link-character insert:", err)
		followupEphemeral(s, i, "Something went wrong while linking the character! Try again later.")
		return
	}

	editOriginal(s, i, fmt.Sprintf("✅ Character linked!\n**%s** — Level %d %s (%s)", char.Name, char.Level, char.Class, char.League))
	app.announceCharacterLink(s, i, char)
}

// sendSwapMenu asks the user which linked character to replace.
// newPrefixedName is the GamePrefixedName of the character being linked; it rides along in the custom ID.
func (app *application) sendSwapMenu(s *discordgo.Session, i *discordgo.InteractionCreate, existing []database.Character, newPrefixedName string) {
	_, newName := ggg.ParseGamePrefixedName(newPrefixedName)

	options := make([]discordgo.SelectMenuOption, len(existing))
	for idx, c := range existing {
		options[idx] = discordgo.SelectMenuOption{
			Label:       fmt.Sprintf("Unlink %s (Lv. %d %s)", c.Name, c.Level, c.Class),
			Value:       ggg.GamePrefixedName(c.Game, c.Name),
			Description: fmt.Sprintf("Replace with %s", newName),
		}
	}

	content := fmt.Sprintf("You already have %d characters linked. To link **%s**, you must first unlink one of your current characters:",
		maxLinkedCharacters, newName)
	updateMessage(s, i, content,
		selectMenuRow(swapCharacterSelectID+":"+newPrefixedName, "Select a character to replace...", options))
}

// handleSwapCharacterSelect unlinks the chosen character and links the new one.
func (app *application) handleSwapCharacterSelect(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.MessageComponentData()
	if len(data.Values) == 0 {
		return
	}
	oldGame, oldName := ggg.ParseGamePrefixedName(data.Values[0])
	// CustomID is swapCharacterSelectID + ":" + GamePrefixedName of the new character.
	newPrefixed, ok := strings.CutPrefix(data.CustomID, swapCharacterSelectID+":")
	if !ok {
		respondEphemeral(s, i, "Invalid swap state. Run `/link-character` again.")
		return
	}
	newGame, newName := ggg.ParseGamePrefixedName(newPrefixed)

	user, ok := app.linkedUser(s, i)
	if !ok {
		return
	}
	if !deferUpdate(s, i) {
		return
	}

	// Fetch the new character before any delete, so a GGG failure changes nothing.
	char, err := app.fetchCharacterToLink(user, i.GuildID, newGame, newName)
	if err != nil {
		log.Println("swap-character fetch:", err)
		followupEphemeral(s, i, gggErrorMessage(err))
		return
	}

	if err := app.models.Characters.Replace(user.ID, oldGame, oldName, char); err != nil {
		if errors.Is(err, database.ErrNotFound) {
			followupEphemeral(s, i, "That character is no longer linked. Run `/link-character` again.")
			return
		}
		if database.IsDuplicate(err) {
			followupEphemeral(s, i, "That character is already linked to your account.")
			return
		}
		log.Println("swap-character replace:", err)
		followupEphemeral(s, i, "Something went wrong while swapping characters! Nothing was changed. Try again later.")
		return
	}

	editOriginal(s, i, fmt.Sprintf("🔄 **Swap complete!**\nUnlinked **%s** and linked **%s** (Lv. %d %s).", oldName, char.Name, char.Level, char.Class))
	app.announceCharacterLink(s, i, char)
}

// handleRemoveCharacterSelect runs when the user picks a character from the /remove-character menu.
func (app *application) handleRemoveCharacterSelect(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.MessageComponentData()
	if len(data.Values) == 0 {
		return
	}
	game, name := ggg.ParseGamePrefixedName(data.Values[0])

	if err := app.models.Characters.Delete(interactionUser(i).ID, name, game); err != nil {
		log.Println("remove-character delete:", err)
		respondEphemeral(s, i, "Something went wrong while removing the character! Try again later.")
		return
	}

	updateMessage(s, i, fmt.Sprintf("✅ **Character removed!**\n**%s** has been unlinked from your account.", name))
}

// fetchCharacterToLink reads the character's current details from GGG and
// returns the row to store. guildID is empty when the interaction is in a DM.
func (app *application) fetchCharacterToLink(user database.User, guildID, game, name string) (database.Character, error) {
	detail, err := ggg.NewClient(user.OauthAccessToken, app.config.userAgent).FetchCharacter(name, game)
	if err != nil {
		return database.Character{}, err
	}

	char := database.Character{
		UserID:     user.ID,
		Name:       detail.Name,
		Game:       game,
		Realm:      detail.Realm,
		Class:      detail.Class,
		League:     detail.League,
		Level:      detail.Level,
		Experience: detail.Experience,
	}
	if guildID != "" {
		char.GuildID = &guildID
	}
	return char, nil
}

// announceCharacterLink posts a public message in the guild's active channel, when one is set.
func (app *application) announceCharacterLink(s *discordgo.Session, i *discordgo.InteractionCreate, char database.Character) {
	if i.GuildID == "" {
		return
	}

	cfg, err := app.models.GuildConfigs.Get(i.GuildID)
	if errors.Is(err, database.ErrNotFound) {
		return
	}
	if err != nil {
		log.Println("announce get guild config:", err)
		return
	}

	message := fmt.Sprintf("📢 **%s** linked **%s** - Level %d (%s)!", interactionUser(i).Username, char.Name, char.Level, char.League)
	if _, err := s.ChannelMessageSend(cfg.ActiveChannelID, message); err != nil {
		log.Println("announce send:", err)
	}
}

// gggErrorMessage turns a GGG API error into text for the user.
func gggErrorMessage(err error) string {
	var rateErr *ggg.RateLimitError
	if errors.As(err, &rateErr) {
		return fmt.Sprintf("⚠️ **Rate limited!**\n\nThe Path of Exile API is requesting a cooldown. Please try again in **%v**.", rateErr.RetryAfter.Round(time.Second))
	}
	return "Could not fetch your characters from Path of Exile. Your link may have expired. Run `/link-account` to link again."
}
