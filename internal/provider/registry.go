package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// providerResources lists every resource the provider offers.
//
// The list lives here rather than on the provider type so that adding a
// resource touches one file, and so the schema tests can walk it without
// building a provider.
func providerResources() []func() resource.Resource {
	return []func() resource.Resource{
		NewTeamResource,
		NewChannelResource,
		NewUserResource,
		NewTeamMemberResource,
		NewChannelMemberResource,
		NewGuestInvitationResource,
		NewTeamInvitationResource,
		NewBotResource,
		NewUserAccessTokenResource,
		NewIncomingWebhookResource,
		NewOutgoingWebhookResource,
		NewCommandResource,
		NewOAuthAppResource,
		NewOutgoingOAuthConnectionResource,
		NewSchemeResource,
		NewRoleResource,
		NewGroupResource,
		NewGroupMemberResource,
		NewGroupTeamResource,
		NewGroupChannelResource,
		NewPostResource,
		NewReactionResource,
		NewEmojiResource,
		NewChannelBookmarkResource,
		NewPreferenceResource,
		NewConfigResource,
		NewLicenseResource,
		NewTermsOfServiceResource,
		NewChannelModerationResource,
		NewPluginResource,
		NewSidebarCategoryResource,
		NewProfileAttributeResource,
		NewTeamIconResource,
		NewProfileImageResource,
		NewBrandImageResource,
		NewRemoteClusterResource,
		NewSharedChannelRemoteResource,
		NewRetentionPolicyResource,
		NewLDAPGroupLinkResource,
		NewScheduledPostResource,
		NewJobResource,
	}
}

// providerDataSources lists every data source the provider offers.
func providerDataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewMeDataSource,
		NewTeamDataSource,
		NewTeamsDataSource,
		NewChannelDataSource,
		NewChannelsDataSource,
		NewUserDataSource,
		NewUsersDataSource,
		NewBotDataSource,
		NewBotsDataSource,
		NewSchemeDataSource,
		NewSchemesDataSource,
		NewRoleDataSource,
		NewRolesDataSource,
		NewGroupDataSource,
		NewGroupsDataSource,
		NewEmojiDataSource,
		NewEmojisDataSource,
		NewIncomingWebhookDataSource,
		NewIncomingWebhooksDataSource,
		NewOutgoingWebhookDataSource,
		NewOutgoingWebhooksDataSource,
		NewCommandDataSource,
		NewCommandsDataSource,
		NewOAuthAppDataSource,
		NewOAuthAppsDataSource,
		NewConfigDataSource,
		NewLicenseDataSource,
		NewServerDataSource,
		NewPluginsDataSource,
		NewTeamMembersDataSource,
		NewChannelMembersDataSource,
		NewPreferencesDataSource,
	}
}
