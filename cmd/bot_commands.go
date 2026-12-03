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

// Component custom IDs. Discord sends the ID back when the user picks from a menu.
const (
	setChannelSelectID      = "set-channel"
	linkCharacterSelectID   = "link-character-select"
	removeCharacterSelectID = "remove-character-select"
	// swapCharacterSelectID is followed by ":" and the GamePrefixedName of the character to link.
	swapCharacterSelectID = "swap-character-select"
)

type command struct {
	definition *discordgo.ApplicationCommand
	handler    interactionHandler
}

// commands returns every slash command, keyed by name.
func (app *application) commands() map[string]command {
	manageServer := int64(discordgo.PermissionManageServer)
	noDMs := false

	list := []command{
		{
			definition: &discordgo.ApplicationCommand{
				Name:        "set-channel",
				Description: "Set the channel where the bot posts announcements",
				// Only members who can manage the server see this command, and never in DMs.
				DefaultMemberPermissions: &manageServer,
				DMPermission:             &noDMs,
			},
			handler: app.handleSetChannel,
		},
		{
			definition: &discordgo.ApplicationCommand{
				Name:        "link-account",
				Description: "Link your Path of Exile account via OAuth",
			},
			handler: app.handleLinkAccount,
		},
		{
			definition: &discordgo.ApplicationCommand{
				Name:        "link-character",
				Description: "Link a specific character for tracking",
			},
			handler: app.handleLinkCharacter,
		},
		{
			definition: &discordgo.ApplicationCommand{
				Name:        "remove-character",
				Description: "Unlink a character from your account",
			},
			handler: app.handleRemoveCharacter,
		},
	}

	byName := make(map[string]command, len(list))
	for _, c := range list {
		byName[c.definition.Name] = c
	}
	return byName
}

// componentHandlers returns the handlers for select menus, keyed by custom ID.
func (app *application) componentHandlers() map[string]interactionHandler {
	return map[string]interactionHandler{
		setChannelSelectID:      app.handleSetChannelSelect,
		linkCharacterSelectID:   app.handleLinkCharacterSelect,
		removeCharacterSelectID: app.handleRemoveCharacterSelect,
		swapCharacterSelectID:   app.handleSwapCharacterSelect,
	}
}

// interactionRouter returns the single handler registered with discordgo.
// discordgo calls every registered handler for every interaction, so the dispatch happens here.
func (app *application) interactionRouter() interactionHandler {
	commands := app.commands()
	components := app.componentHandlers()

	return func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		switch i.Type {
		case discordgo.InteractionApplicationCommand:
			if c, ok := commands[i.ApplicationCommandData().Name]; ok {
				c.handler(s, i)
			}
		case discordgo.InteractionMessageComponent:
			// A custom ID is either "name" or "name:argument".
			name, _, _ := strings.Cut(i.MessageComponentData().CustomID, ":")
			if h, ok := components[name]; ok {
				h(s, i)
			}
		}
	}
}

// handleSetChannel shows a channel picker. The choice goes to handleSetChannelSelect.
func (app *application) handleSetChannel(s *discordgo.Session, i *discordgo.InteractionCreate) {
	respondEphemeral(s, i, "Select a channel for POE Herald to message in.",
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					MenuType:     discordgo.ChannelSelectMenu,
					CustomID:     setChannelSelectID,
					ChannelTypes: []discordgo.ChannelType{discordgo.ChannelTypeGuildText},
				},
			},
		})
}

func (app *application) handleSetChannelSelect(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.MessageComponentData()
	if len(data.Values) == 0 {
		return
	}

	channelID := data.Values[0]
	channel, ok := data.Resolved.Channels[channelID]
	if !ok {
		respondEphemeral(s, i, "Unable to find channel!")
		return
	}

	// Use the interaction's guild ID. The resolved channel is a partial object
	// and Discord does not promise its GuildID.
	err := app.models.GuildConfigs.Upsert(database.GuildConfig{
		ID:                i.GuildID,
		ActiveChannelID:   channelID,
		ActiveChannelName: channel.Name,
	})
	if err != nil {
		log.Println("set-channel upsert:", err)
		respondEphemeral(s, i, "Unable to set channel!")
		return
	}

	respondEphemeral(s, i, fmt.Sprintf("Channel `%v` has been set as your active channel.", channel.Name))
}

// handleLinkAccount replies with an OAuth link, then waits in the background for the
// browser flow to finish. OAuth can take minutes, which is longer than an interaction lives,
// so the confirmation is sent as a DM.
func (app *application) handleLinkAccount(s *discordgo.Session, i *discordgo.InteractionCreate) {
	user := interactionUser(i)

	intro := "Click the link below to link your Path of Exile account:"
	existing, err := app.models.Users.Get(user.ID)
	switch {
	case err == nil:
		// Linking again is allowed because GGG tokens expire and cannot be renewed forever.
		intro = fmt.Sprintf("You are already linked as **%s**. Use `/link-character` to link a character.\n"+
			"If your link stopped working, click below to link again:", existing.GGGAccountName)
	case !errors.Is(err, database.ErrNotFound):
		log.Println("link-account get user:", err)
		respondEphemeral(s, i, "Something went wrong! Try again later.")
		return
	}

	link, result, err := app.startOAuthLink(user.ID)
	if err != nil {
		log.Println("link-account generate OAuth link:", err)
		respondEphemeral(s, i, "Something went wrong! Try again later.")
		return
	}

	respondEphemeral(s, i, intro+"\n\n"+link)

	go func() {
		select {
		case linked := <-result:
			if !linked {
				return
			}
			channel, err := s.UserChannelCreate(user.ID)
			if err != nil {
				log.Println("link-account create DM channel:", err)
				return
			}
			msg := fmt.Sprintf("✅ %s, your Path of Exile account has been successfully linked! Use `/link-character` to track a character.", user.Mention())
			if _, err := s.ChannelMessageSend(channel.ID, msg); err != nil {
				log.Println("link-account send DM:", err)
			}
		case <-time.After(oauthStateTTL + time.Minute):
			// The user never finished the browser flow. Stop waiting so the goroutine can end.
			// The extra minute covers a callback that starts just before the state expires.
		}
	}()
}

// handleLinkCharacter lists the user's league characters from GGG in a select menu.
func (app *application) handleLinkCharacter(s *discordgo.Session, i *discordgo.InteractionCreate) {
	user, ok := app.linkedUser(s, i)
	if !ok {
		return
	}

	// The GGG call below can take longer than Discord's 3 seconds, so acknowledge first.
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	})
	if err != nil {
		log.Println("link-character defer:", err)
		return
	}

	characters, err := ggg.NewClient(user.OauthAccessToken, app.config.userAgent).FetchCharacters()
	if err != nil {
		log.Println("link-character fetch characters:", err)
		followupEphemeral(s, i, gggErrorMessage(err))
		return
	}

	filtered := ggg.FilterLeagueCharacters(characters, maxSelectOptions)
	if len(filtered) == 0 {
		followupEphemeral(s, i, "No active league characters found on your account.")
		return
	}

	options := make([]discordgo.SelectMenuOption, len(filtered))
	for idx, c := range filtered {
		options[idx] = characterOption(ggg.GamePrefixedName(c.Game, c.Name), c.Name, c.Class, c.League, c.Level)
	}
	followupEphemeral(s, i, "Select a character to link:",
		selectMenuRow(linkCharacterSelectID, "Choose a character...", options))
}

// handleRemoveCharacter lists the user's linked characters in a select menu.
func (app *application) handleRemoveCharacter(s *discordgo.Session, i *discordgo.InteractionCreate) {
	chars, err := app.models.Characters.ListByUserID(interactionUser(i).ID)
	if err != nil {
		log.Println("remove-character list:", err)
		respondEphemeral(s, i, "Something went wrong! Try again later.")
		return
	}
	if len(chars) == 0 {
		respondEphemeral(s, i, "You have no linked characters.")
		return
	}

	options := make([]discordgo.SelectMenuOption, len(chars))
	for idx, c := range chars {
		options[idx] = characterOption(ggg.GamePrefixedName(c.Game, c.Name), c.Name, c.Class, c.League, c.Level)
	}
	respondEphemeral(s, i, "Select a character to remove from your account:",
		selectMenuRow(removeCharacterSelectID, "Choose a character...", options))
}
