package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/mattermost/mattermost/server/public/model"

	"github.com/slop-place/terraform-provider-mattermost/internal/mmclient"
)

var (
	_ resource.Resource                = (*guestInvitationResource)(nil)
	_ resource.ResourceWithConfigure   = (*guestInvitationResource)(nil)
	_ resource.ResourceWithImportState = (*guestInvitationResource)(nil)
)

// sentInvitation is what the resource round-trips: the invitation that was
// sent, and what the server said about each address.
type sentInvitation struct {
	// ID identifies the invitation in Terraform state. Mattermost gives an
	// invitation no identifier of its own, so it is the team and the sorted
	// addresses.
	ID string
	// Delivered lists the addresses the server accepted.
	Delivered []string
	// SentAt is when the invitation was sent (RFC 3339).
	SentAt string
}

type guestInvitationResource = crud[guestInvitationModel, sentInvitation, *guestInvitationModel]

type guestInvitationModel struct {
	ID         types.String `tfsdk:"id"`
	TeamID     types.String `tfsdk:"team_id"`
	Emails     types.Set    `tfsdk:"emails"`
	ChannelIDs types.Set    `tfsdk:"channel_ids"`
	Message    types.String `tfsdk:"message"`
	MagicLink  types.Bool   `tfsdk:"magic_link"`
	Delivered  types.List   `tfsdk:"delivered"`
	SentAt     types.String `tfsdk:"sent_at"`
}

// GetID reports the identifier held in state.
func (m *guestInvitationModel) GetID() types.String { return m.ID }

// Apply copies a sent invitation into the model.
func (m *guestInvitationModel) Apply(inv *sentInvitation) {
	m.ID = types.StringValue(inv.ID)
	m.Delivered = stringList(inv.Delivered)
	m.SentAt = optString(inv.SentAt)
}

// NewGuestInvitationResource returns the mattermost_guest_invitation resource.
func NewGuestInvitationResource() resource.Resource {
	return &guestInvitationResource{
		name:  "guest_invitation",
		label: "guest invitation",
		schema: schema.Schema{
			MarkdownDescription: "An invitation for people outside your organisation to join a " +
				"team as guests, with access to the channels you name.\n\n" +
				"With `magic_link`, the invitation carries a link that signs the guest in without " +
				"a password. Otherwise it carries an ordinary signup link.\n\n" +
				"## What this resource is, and is not\n\n" +
				"Sending an invitation is an act, not a state. Mattermost offers no way to read a " +
				"pending invitation back, and the only way to cancel one — " +
				"`DELETE /teams/invites/email` — invalidates *every* outstanding invitation on " +
				"the server, not just this one. So:\n\n" +
				"- **Reading does nothing.** Terraform cannot tell whether an invitation was " +
				"accepted, expired, or revoked in the system console.\n" +
				"- **Destroying does nothing.** The resource leaves state and the invitation " +
				"stands until it expires, which Mattermost does after 48 hours. A warning says so.\n" +
				"- **Every attribute forces replacement,** so changing one re-sends the " +
				"invitation. That is the only sensible reading of a change: an invitation already " +
				"sent cannot be edited.\n\n" +
				"To send the same invitation again — because it expired, or the mail went " +
				"astray — use `terraform apply -replace`.\n\n" +
				"Once a guest accepts, they are an ordinary account, and " +
				"`mattermost_team_member` and `mattermost_channel_member` manage their access " +
				"from then on. The [guests guide](../guides/guests) shows how to find them " +
				"without breaking a plan while they have not accepted yet.\n\n" +
				"Requires a licence with guest accounts, `GuestAccountsSettings.Enable`, and " +
				"`ServiceSettings.EnableEmailInvitations` — which says nothing about guests and " +
				"is checked before the licence, so a server without it answers `501` however " +
				"well guests are set up. `magic_link` needs " +
				"`GuestAccountsSettings.EnableGuestMagicLink` as well. And the server needs " +
				"working SMTP, since the invitation is an email.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Identifier of the invitation in Terraform state: the team " +
						"and the addresses it went to. Mattermost gives an invitation no " +
						"identifier of its own.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team to invite the guests to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("team ID")},
				},
				"emails": schema.SetAttribute{
					Required:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Addresses to invite.",
					PlanModifiers:       []planmodifier.Set{setplanmodifier.RequiresReplace()},
					Validators:          []validatorSet{nonEmptySet("emails")},
				},
				"channel_ids": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					MarkdownDescription: "IDs of the channels the guests are given access to. A " +
						"guest can only see the channels they are invited to, so an invitation " +
						"naming none would let them in and show them nothing.",
					PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
					Validators:    []validatorSet{nonEmptySet("channel_ids")},
				},
				"message": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "A note to include in the invitation email.",
					PlanModifiers:       []planModifierString{requiresReplace()},
				},
				"magic_link": schema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Send a link that signs the guest in without a password, " +
						"rather than one that asks them to create an account. Requires " +
						"`GuestAccountsSettings.EnableGuestMagicLink`.",
					PlanModifiers: []planmodifier.Bool{requiresReplaceBool()},
				},
				"delivered": schema.ListAttribute{
					Computed:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Addresses the server accepted the invitation for. An " +
						"address it refused fails the apply rather than appearing here.",
					PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				},
				"sent_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the invitation was sent (RFC 3339).",
					PlanModifiers:       []planModifierString{useStateForUnknown()},
				},
			},
		},
		createFn: sendGuestInvitation,
		readFn: func(
			_ context.Context, _ *mmclient.Client, id string, state *guestInvitationModel,
		) (*sentInvitation, error) {
			// There is nothing to read. Mattermost has no endpoint that reports
			// a pending invitation, so state is kept as it was: the record that
			// an invitation was sent, not a claim about what became of it.
			return &sentInvitation{
				ID:        id,
				Delivered: stringsFromList(state.Delivered),
				SentAt:    strValue(state.SentAt),
			}, nil
		},
		deleteFn: deleteUnsupported[guestInvitationModel, sentInvitation](
			"guest invitation",
			"by waiting for it to expire, which Mattermost does after 48 hours, or by "+
				"invalidating every outstanding invitation on the server in the system console"),
		noImport: true,
	}
}

// sendGuestInvitation sends the invitation and reports what the server made of
// each address.
func sendGuestInvitation(
	ctx context.Context, c *mmclient.Client, plan *guestInvitationModel, diags *diagnostics,
) (*sentInvitation, error) {
	emails := toStringSlice(ctx, plan.Emails, diags)
	channels := toStringSlice(ctx, plan.ChannelIDs, diags)

	if diags.HasError() {
		return nil, nil
	}

	invite := &model.GuestsInvite{
		Emails:   emails,
		Channels: channels,
		Message:  strValue(plan.Message),
	}

	results, err := inviteGuests(ctx, c, strValue(plan.TeamID), invite, boolValue(plan.MagicLink))
	if err != nil {
		return nil, invitationError(err)
	}

	return recordInvitation(strValue(plan.TeamID), emails, results, diags), nil
}

// recordInvitation turns the server's per-address verdicts into the record the
// resource keeps, or into an error when it refused an address.
//
// The graceful form answers 200 whatever happened and reports the failures in
// the body, so an address the server would not send to has to be looked for:
// left alone it would appear to have been invited.
func recordInvitation(
	teamID string, emails []string, results []*model.EmailInviteWithError, diags *diagnostics,
) *sentInvitation {
	var refused []string

	for _, result := range results {
		if result != nil && result.Error != nil {
			refused = append(refused, fmt.Sprintf("%s: %s", result.Email, result.Error.Message))
		}
	}

	if len(refused) > 0 {
		diags.AddAttributeError(pathRoot("emails"), "The invitation was not sent to everyone",
			"Mattermost refused these addresses:\n  - "+strings.Join(refused, "\n  - "))

		return nil
	}

	return &sentInvitation{
		ID:        invitationID(teamID, emails),
		Delivered: sortedStrings(emails),
		SentAt:    nowRFC3339(),
	}
}

// inviteGuests posts the invitation.
//
// Client4 has InviteGuestsToTeamGracefully, but it cannot ask for a magic
// link: the flag is a query parameter the method does not pass. The request is
// therefore built here rather than going through it.
func inviteGuests(
	ctx context.Context,
	c *mmclient.Client,
	teamID string,
	invite *model.GuestsInvite,
	magicLink bool,
) ([]*model.EmailInviteWithError, error) {
	body, err := json.Marshal(invite)
	if err != nil {
		return nil, fmt.Errorf("encoding the invitation: %w", err)
	}

	query := url.Values{"graceful": {"true"}}
	if magicLink {
		query.Set("guest_magic_link", "true")
	}

	path := fmt.Sprintf("/teams/%s/invite-guests/email?%s", teamID, query.Encode())

	resp, err := c.DoAPIPost(ctx, path, string(body))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	var results []*model.EmailInviteWithError
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, fmt.Errorf("reading what the server made of the invitation: %w", err)
	}

	return results, nil
}

// emailRateLimited is the identifier Mattermost answers with, as 413, when a
// sender has invited too many people too quickly.
const emailRateLimited = "app.email.rate_limit_exceeded.app_error"

// rateLimitedError explains a limit the server's own message does not.
//
// It deliberately does not wrap the error it came from: the diagnostic the
// resource framework builds runs everything through mmclient.Classify, which
// would find the server's error again down the chain and render that instead
// of this.
type rateLimitedError struct{ said string }

func (e *rateLimitedError) Error() string {
	return "Mattermost limits how many invitations one account may send in an hour, and " +
		"this account has reached it. The limit is per sender, so it is spent by every " +
		"address in every invitation this token has sent, not by this apply alone. Wait " +
		"and apply again — the allowance refills gradually — or send from another " +
		"account.\n\nThe server said:\n  " + e.said
}

// invitationError makes the server's refusal legible.
//
// The rate-limit message is worth intercepting because Mattermost renders it
// from a template it does not fill in: what reaches the client says "Timer
// will be reset after <no value> seconds", which tells nobody anything.
func invitationError(err error) error {
	if mmclient.ErrorID(err) != emailRateLimited {
		return err
	}

	return &rateLimitedError{said: mmclient.Classify(err).Error()}
}

// invitationID names an invitation by what it was: a team and a set of
// addresses.
func invitationID(teamID string, emails []string) string {
	return teamID + ":" + strings.Join(sortedStrings(emails), ",")
}

var (
	_ resource.Resource              = (*teamInvitationResource)(nil)
	_ resource.ResourceWithConfigure = (*teamInvitationResource)(nil)
)

type teamInvitationResource = crud[teamInvitationModel, sentInvitation, *teamInvitationModel]

type teamInvitationModel struct {
	ID         types.String `tfsdk:"id"`
	TeamID     types.String `tfsdk:"team_id"`
	Emails     types.Set    `tfsdk:"emails"`
	ChannelIDs types.Set    `tfsdk:"channel_ids"`
	Message    types.String `tfsdk:"message"`
	Delivered  types.List   `tfsdk:"delivered"`
	SentAt     types.String `tfsdk:"sent_at"`
}

// GetID reports the identifier held in state.
func (m *teamInvitationModel) GetID() types.String { return m.ID }

// Apply copies a sent invitation into the model.
func (m *teamInvitationModel) Apply(inv *sentInvitation) {
	m.ID = types.StringValue(inv.ID)
	m.Delivered = stringList(inv.Delivered)
	m.SentAt = optString(inv.SentAt)
}

// NewTeamInvitationResource returns the mattermost_team_invitation resource.
func NewTeamInvitationResource() resource.Resource {
	return &teamInvitationResource{
		name:  "team_invitation",
		label: "team invitation",
		schema: schema.Schema{
			MarkdownDescription: "An invitation for people to join a team as ordinary members.\n\n" +
				"This is `mattermost_guest_invitation` for members rather than guests: the " +
				"invitee joins with the run of the team instead of the channels you name, and " +
				"needs no guest licence. To invite someone as a guest, or to send a link that " +
				"signs them in without a password, use `mattermost_guest_invitation`.\n\n" +
				"The same caveats apply, and they are worth repeating: **reading does nothing** " +
				"and **destroying does nothing**, because Mattermost offers no way to read a " +
				"pending invitation and no way to cancel one on its own. Every attribute forces " +
				"replacement, so a change re-sends. Use `terraform apply -replace` to send the " +
				"same invitation again. The [guests guide](../guides/guests) covers both " +
				"resources.\n\n" +
				"Requires `ServiceSettings.EnableEmailInvitations` and working SMTP.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed: true,
					MarkdownDescription: "Identifier of the invitation in Terraform state: the team " +
						"and the addresses it went to.",
					PlanModifiers: []planModifierString{useStateForUnknown()},
				},
				"team_id": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "ID of the team to invite the members to.",
					PlanModifiers:       []planModifierString{requiresReplace()},
					Validators:          []validatorString{idValidator("team ID")},
				},
				"emails": schema.SetAttribute{
					Required:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Addresses to invite.",
					PlanModifiers:       []planmodifier.Set{setplanmodifier.RequiresReplace()},
					Validators:          []validatorSet{nonEmptySet("emails")},
				},
				"channel_ids": schema.SetAttribute{
					Optional:    true,
					ElementType: types.StringType,
					MarkdownDescription: "IDs of channels to add the new members to as well as the " +
						"team. Unlike a guest, a member who is named no channels still joins the " +
						"team and can find the open ones themselves.",
					PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
					Validators:    []validatorSet{nonEmptySet("channel_ids")},
				},
				"message": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "A note to include in the invitation email.",
					PlanModifiers:       []planModifierString{requiresReplace()},
				},
				"delivered": schema.ListAttribute{
					Computed:    true,
					ElementType: types.StringType,
					MarkdownDescription: "Addresses the server accepted the invitation for. An " +
						"address it refused fails the apply rather than appearing here.",
					PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				},
				"sent_at": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "When the invitation was sent (RFC 3339).",
					PlanModifiers:       []planModifierString{useStateForUnknown()},
				},
			},
		},
		createFn: sendTeamInvitation,
		readFn: func(
			_ context.Context, _ *mmclient.Client, id string, state *teamInvitationModel,
		) (*sentInvitation, error) {
			return &sentInvitation{
				ID:        id,
				Delivered: stringsFromList(state.Delivered),
				SentAt:    strValue(state.SentAt),
			}, nil
		},
		deleteFn: deleteUnsupported[teamInvitationModel, sentInvitation](
			"team invitation",
			"by waiting for it to expire, which Mattermost does after 48 hours, or by "+
				"invalidating every outstanding invitation on the server in the system console"),
		noImport: true,
	}
}

// sendTeamInvitation sends the invitation and reports what the server made of
// each address.
func sendTeamInvitation(
	ctx context.Context, c *mmclient.Client, plan *teamInvitationModel, diags *diagnostics,
) (*sentInvitation, error) {
	emails := toStringSlice(ctx, plan.Emails, diags)
	channels := toStringSlice(ctx, plan.ChannelIDs, diags)

	if diags.HasError() {
		return nil, nil
	}

	teamID := strValue(plan.TeamID)
	message := strValue(plan.Message)

	var (
		results []*model.EmailInviteWithError
		err     error
	)

	// The endpoint takes either a bare list of addresses or an object naming
	// channels and a message, and the plain form is what the server's own
	// clients send when there is nothing more to say.
	if len(channels) == 0 && message == "" {
		results, _, err = c.InviteUsersToTeamGracefully(ctx, teamID, emails)
	} else {
		results, _, err = c.InviteUsersToTeamAndChannelsGracefully(
			ctx, teamID, emails, channels, message)
	}

	if err != nil {
		return nil, invitationError(err)
	}

	return recordInvitation(teamID, emails, results, diags), nil
}
