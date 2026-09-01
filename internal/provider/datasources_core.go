package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

// --- the authenticated account -------------------------------------------

// NewMeDataSource returns the mattermost_me data source.
func NewMeDataSource() datasource.DataSource {
	return &singletonDataSource[model.User]{
		name: "me",
		description: "The account the provider authenticates as.\n\nUseful for naming the owner of " +
			"a bot or an integration without hard-coding an identifier.",
		entity: userEntity(),
		getFn: func(ctx context.Context, c *mmclient.Client) (*model.User, error) {
			user, _, err := c.GetMe(ctx, "")

			return user, err
		},
	}
}

// --- teams ---------------------------------------------------------------

// NewTeamDataSource returns the mattermost_team data source.
func NewTeamDataSource() datasource.DataSource {
	return &lookupDataSource[model.Team]{
		name:        "team",
		description: "One team, looked up by its identifier or by its URL slug.",
		entity:      teamEntity(),
		selectors: []selector[model.Team]{
			{
				attr:        "id",
				description: "Identifier of the team.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Team, error) {
					team, _, err := c.GetTeam(ctx, id, "")

					return team, err
				},
			},
			{
				attr:        "name",
				description: "URL slug of the team.",
				getFn: func(ctx context.Context, c *mmclient.Client, name string) (*model.Team, error) {
					team, _, err := c.GetTeamByName(ctx, name, "")

					return team, err
				},
			},
		},
	}
}

// NewTeamsDataSource returns the mattermost_teams data source.
func NewTeamsDataSource() datasource.DataSource {
	return &collectionDataSource[model.Team]{
		name:        "teams",
		description: "Every team on the server.",
		itemsAttr:   "teams",
		entity:      teamEntity(),
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*model.Team, error) {
			return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Team, error) {
				teams, _, err := c.GetAllTeams(ctx, "", page, perPage)

				return teams, err
			})
		},
	}
}

// --- channels ------------------------------------------------------------

// NewChannelDataSource returns the mattermost_channel data source.
func NewChannelDataSource() datasource.DataSource {
	return &lookupDataSource[model.Channel]{
		name: "channel",
		description: "One channel, looked up by its identifier, or by its URL slug within a team.\n\n" +
			"Looking a channel up by name needs `team_id` as well, because a slug is only unique " +
			"within its team.",
		entity: channelEntity(),
		context: map[string]dschema.Attribute{
			"team_id": optionalString(
				"ID of the team to resolve `name` within. Required when `name` is used."),
		},
		contextFn: func(ctx context.Context, req *lookupRequest) error {
			teamID, err := req.Get(ctx, "team_id")
			if err != nil {
				return err
			}
			req.values["team_id"] = teamID

			return nil
		},
		selectors: []selector[model.Channel]{
			{
				attr:        "id",
				description: "Identifier of the channel.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, id string,
				) (*model.Channel, error) {
					channel, _, err := c.GetChannel(ctx, id)

					return channel, err
				},
			},
			{
				attr:        "name",
				description: "URL slug of the channel, resolved within `team_id`.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, name string,
				) (*model.Channel, error) {
					teamID := lookupValue(ctx, "team_id")
					if teamID == "" {
						return nil, errChannelNeedsTeam
					}
					channel, _, err := c.GetChannelByName(ctx, name, teamID, "")

					return channel, err
				},
			},
		},
	}
}

// NewChannelsDataSource returns the mattermost_channels data source.
func NewChannelsDataSource() datasource.DataSource {
	return &collectionDataSource[model.Channel]{
		name: "channels",
		description: "Channels on the server: every one of them, or the public channels of one " +
			"team when `team_id` is given.",
		itemsAttr: "channels",
		entity:    channelEntity(),
		inputs: map[string]dschema.Attribute{
			"team_id": optionalString(
				"ID of a team to list the public channels of. Unset lists every channel on the " +
					"server, private ones included."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.Channel, error) {
			if teamID := inputs["team_id"]; teamID != "" {
				return listAll(ctx,
					func(ctx context.Context, page, perPage int) ([]*model.Channel, error) {
						channels, _, err := c.GetPublicChannelsForTeam(ctx, teamID, page, perPage, "")

						return channels, err
					})
			}

			return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Channel, error) {
				channels, _, err := c.GetAllChannels(ctx, page, perPage, "")
				if err != nil {
					return nil, err
				}

				// The server-wide listing answers with channels carrying their
				// team's name and display name alongside; only the channel
				// itself is presented here.
				out := make([]*model.Channel, 0, len(channels))
				for _, ch := range channels {
					out = append(out, &ch.Channel)
				}

				return out, nil
			})
		},
	}
}

// --- users ---------------------------------------------------------------

// NewUserDataSource returns the mattermost_user data source.
func NewUserDataSource() datasource.DataSource {
	return &lookupDataSource[model.User]{
		name:        "user",
		description: "One user account, looked up by its identifier, username or email address.",
		entity:      userEntity(),
		selectors: []selector[model.User]{
			{
				attr:        "id",
				description: "Identifier of the account.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.User, error) {
					user, _, err := c.GetUser(ctx, id, "")

					return user, err
				},
			},
			{
				attr:        "username",
				description: "Username of the account.",
				getFn: func(ctx context.Context, c *mmclient.Client, name string) (*model.User, error) {
					user, _, err := c.GetUserByUsername(ctx, name, "")

					return user, err
				},
			},
			{
				attr:        "email",
				description: "Email address of the account.",
				getFn: func(
					ctx context.Context, c *mmclient.Client, email string,
				) (*model.User, error) {
					user, _, err := c.GetUserByEmail(ctx, email, "")

					return user, err
				},
			},
		},
	}
}

// NewUsersDataSource returns the mattermost_users data source.
func NewUsersDataSource() datasource.DataSource {
	return &collectionDataSource[model.User]{
		name: "users",
		description: "User accounts on the server: every one of them, or the members of one team " +
			"when `team_id` is given.",
		itemsAttr: "users",
		entity:    userEntity(),
		inputs: map[string]dschema.Attribute{
			"team_id": optionalString(
				"ID of a team to list the members of. Unset lists every account on the server."),
		},
		listFn: func(
			ctx context.Context, c *mmclient.Client, inputs map[string]string,
		) ([]*model.User, error) {
			if teamID := inputs["team_id"]; teamID != "" {
				return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.User, error) {
					users, _, err := c.GetUsersInTeam(ctx, teamID, page, perPage, "")

					return users, err
				})
			}

			return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.User, error) {
				users, _, err := c.GetUsers(ctx, page, perPage, "")

				return users, err
			})
		},
	}
}

// --- bots ----------------------------------------------------------------

// NewBotDataSource returns the mattermost_bot data source.
func NewBotDataSource() datasource.DataSource {
	return &lookupDataSource[model.Bot]{
		name:        "bot",
		description: "One bot, looked up by the identifier of the user account behind it.",
		entity:      botEntity(),
		selectors: []selector[model.Bot]{
			{
				attr:        "id",
				description: "Identifier of the bot's user account.",
				getFn: func(ctx context.Context, c *mmclient.Client, id string) (*model.Bot, error) {
					bot, _, err := c.GetBotIncludeDeleted(ctx, id, "")

					return bot, err
				},
			},
		},
	}
}

// NewBotsDataSource returns the mattermost_bots data source.
func NewBotsDataSource() datasource.DataSource {
	return &collectionDataSource[model.Bot]{
		name:        "bots",
		description: "Every bot on the server, disabled ones included.",
		itemsAttr:   "bots",
		entity:      botEntity(),
		listFn: func(
			ctx context.Context, c *mmclient.Client, _ map[string]string,
		) ([]*model.Bot, error) {
			return listAll(ctx, func(ctx context.Context, page, perPage int) ([]*model.Bot, error) {
				bots, _, err := c.GetBotsIncludeDeleted(ctx, page, perPage, "")

				return bots, err
			})
		},
	}
}
