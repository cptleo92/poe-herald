package main

import (
	"fmt"
	"log"

	"github.com/bwmarrin/discordgo"
)

// interactionHandler handles one Discord interaction (a slash command or a component click).
// The "=" makes this an alias, not a new type. discordgo.AddHandler matches handlers by their
// exact func type, so a distinct named type would be rejected as an invalid handler.
type interactionHandler = func(s *discordgo.Session, i *discordgo.InteractionCreate)

func openDiscordSession(botToken string) (*discordgo.Session, error) {
	s, err := discordgo.New("Bot " + botToken)
	if err != nil {
		return nil, err
	}
	s.Identify.Intents = discordgo.IntentsDirectMessages
	return s, nil
}

// interactionUser returns who triggered the interaction.
// Discord fills Member in a server and User in a DM, never both.
func interactionUser(i *discordgo.InteractionCreate) *discordgo.User {
	if i.Member != nil {
		return i.Member.User
	}
	return i.User
}

// Discord gives an interaction 3 seconds for its first response. The helpers below
// cover the three cases:
//   - respondEphemeral: the first (and only) response.
//   - deferUpdate + editOriginal/followupEphemeral: acknowledge now, finish after slow work.

// respondEphemeral sends the first response to an interaction, visible only to the user.
func respondEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, content string, components ...discordgo.MessageComponent) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:    content,
			Flags:      discordgo.MessageFlagsEphemeral,
			Components: components,
		},
	})
	if err != nil {
		log.Println("interaction respond:", err)
	}
}

// followupEphemeral sends a message after the interaction was already acknowledged.
func followupEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, content string, components ...discordgo.MessageComponent) {
	_, err := s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
		Content:    content,
		Flags:      discordgo.MessageFlagsEphemeral,
		Components: components,
	})
	if err != nil {
		log.Println("interaction followup:", err)
	}
}

// updateMessage replaces the message that holds the clicked component. It is a first response.
func updateMessage(s *discordgo.Session, i *discordgo.InteractionCreate, content string, components ...discordgo.MessageComponent) {
	if components == nil {
		// A nil slice is omitted from the JSON, which would leave the old menu in place.
		components = []discordgo.MessageComponent{}
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{Content: content, Components: components},
	})
	if err != nil {
		log.Println("interaction update message:", err)
	}
}

// deferUpdate acknowledges a component click so slow work (a GGG API call) can follow.
// It reports whether the acknowledgement succeeded.
func deferUpdate(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredMessageUpdate,
	})
	if err != nil {
		log.Println("interaction defer:", err)
		return false
	}
	return true
}

// editOriginal replaces the component message after deferUpdate and removes its menu.
func editOriginal(s *discordgo.Session, i *discordgo.InteractionCreate, content string) {
	_, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Content:    &content,
		Components: &[]discordgo.MessageComponent{},
	})
	if err != nil {
		log.Println("interaction edit:", err)
	}
}

// characterOption builds one select-menu entry. Its value is ggg.GamePrefixedName(game, name).
func characterOption(value, name, class, league string, level int) discordgo.SelectMenuOption {
	return discordgo.SelectMenuOption{
		Label:       fmt.Sprintf("%s (Lv. %d %s)", name, level, class),
		Value:       value,
		Description: league,
	}
}

// selectMenuRow wraps a string select menu in the action row Discord requires.
func selectMenuRow(customID, placeholder string, options []discordgo.SelectMenuOption) discordgo.MessageComponent {
	return discordgo.ActionsRow{
		Components: []discordgo.MessageComponent{
			discordgo.SelectMenu{
				CustomID:    customID,
				Placeholder: placeholder,
				Options:     options,
			},
		},
	}
}
