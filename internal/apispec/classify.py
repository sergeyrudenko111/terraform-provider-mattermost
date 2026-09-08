#!/usr/bin/env python3
"""Rebuild classification.json from the rules below.

Every operation in the documented API has to be classified, and the rules here
are where that judgement is written down. Run this after `scrape.py` has caught
the inventory up with a new Mattermost release:

    python3 internal/apispec/classify.py

Then read the diff. A new endpoint that no rule matches is reported rather than
guessed at, and `coverage.py` fails until one is written for it.
"""

import json
import os
import re
import sys

# --- what the provider drives -------------------------------------------
#
# These two tables name the operations the provider actually calls, against
# the resource or data source that calls them. They are maintained by hand,
# because being able to say "this endpoint is what mattermost_team is made of"
# is the whole value of the exercise.

RESOURCE_OPERATIONS = {
    # teams
    "CreateTeam": "mattermost_team", "GetTeam": "mattermost_team",
    "UpdateTeam": "mattermost_team", "SoftDeleteTeam": "mattermost_team",
    "UpdateTeamPrivacy": "mattermost_team", "UpdateTeamScheme": "mattermost_team",
    # channels
    "CreateChannel": "mattermost_channel", "GetChannel": "mattermost_channel",
    "PatchChannel": "mattermost_channel", "DeleteChannel": "mattermost_channel",
    "UpdateChannelPrivacy": "mattermost_channel", "UpdateChannelScheme": "mattermost_channel",
    # users
    "CreateUser": "mattermost_user",
    "GetUser": ["mattermost_user", "mattermost_me"],
    "PatchUser": "mattermost_user", "UpdateUser": "mattermost_user",
    "DeleteUser": "mattermost_user", "UpdateUserActive": "mattermost_user",
    "UpdateUserRoles": "mattermost_user", "UpdateUserPassword": "mattermost_user",
    "UpdateUserAuth": "mattermost_user", "DemoteUserToGuest": "mattermost_user",
    "PromoteGuestToUser": "mattermost_user",
    # memberships
    "AddTeamMember": "mattermost_team_member", "GetTeamMember": "mattermost_team_member",
    "RemoveTeamMember": "mattermost_team_member",
    "UpdateTeamMemberSchemeRoles": "mattermost_team_member",
    "AddChannelMember": "mattermost_channel_member",
    "GetChannelMember": "mattermost_channel_member",
    "RemoveUserFromChannel": "mattermost_channel_member",
    "UpdateChannelMemberSchemeRoles": "mattermost_channel_member",
    "UpdateChannelNotifyProps": "mattermost_channel_member",
    # bots and tokens
    "CreateBot": "mattermost_bot", "GetBot": "mattermost_bot", "PatchBot": "mattermost_bot",
    "EnableBot": "mattermost_bot", "DisableBot": "mattermost_bot", "AssignBot": "mattermost_bot",
    "CreateUserAccessToken": "mattermost_user_access_token",
    "GetUserAccessToken": "mattermost_user_access_token",
    "RevokeUserAccessToken": "mattermost_user_access_token",
    "DisableUserAccessToken": "mattermost_user_access_token",
    "EnableUserAccessToken": "mattermost_user_access_token",
    # integrations
    "CreateIncomingWebhook": "mattermost_incoming_webhook",
    "GetIncomingWebhook": "mattermost_incoming_webhook",
    "UpdateIncomingWebhook": "mattermost_incoming_webhook",
    "DeleteIncomingWebhook": "mattermost_incoming_webhook",
    "CreateOutgoingWebhook": "mattermost_outgoing_webhook",
    "GetOutgoingWebhook": "mattermost_outgoing_webhook",
    "UpdateOutgoingWebhook": "mattermost_outgoing_webhook",
    "DeleteOutgoingWebhook": "mattermost_outgoing_webhook",
    "CreateCommand": "mattermost_command", "GetCommandById": "mattermost_command",
    "UpdateCommand": "mattermost_command", "DeleteCommand": "mattermost_command",
    "MoveCommand": "mattermost_command",
    "CreateOAuthApp": "mattermost_oauth_app", "GetOAuthApp": "mattermost_oauth_app",
    "UpdateOAuthApp": "mattermost_oauth_app", "DeleteOAuthApp": "mattermost_oauth_app",
    "CreateOutgoingOAuthConnection": "mattermost_outgoing_oauth_connection",
    "GetOutgoingOAuthConnection": "mattermost_outgoing_oauth_connection",
    "UpdateOutgoingOAuthConnection": "mattermost_outgoing_oauth_connection",
    "DeleteOutgoingOAuthConnection": "mattermost_outgoing_oauth_connection",
    # permissions and groups
    "CreateScheme": "mattermost_scheme", "GetScheme": "mattermost_scheme",
    "PatchScheme": "mattermost_scheme", "DeleteScheme": "mattermost_scheme",
    "PatchRole": "mattermost_role", "GetRole": "mattermost_role",
    "GetRoleByName": "mattermost_role",
    "CreateGroup": "mattermost_group", "GetGroup": "mattermost_group",
    "PatchGroup": "mattermost_group", "DeleteGroup": "mattermost_group",
    "AddGroupMembers": "mattermost_group_member",
    "DeleteGroupMembers": "mattermost_group_member",
    "GetGroupUsers": "mattermost_group_member",
    "LinkGroupSyncableForTeam": "mattermost_group_team",
    "GetGroupSyncableForTeamId": "mattermost_group_team",
    "PatchGroupSyncableForTeam": "mattermost_group_team",
    "UnlinkGroupSyncableForTeam": "mattermost_group_team",
    "LinkGroupSyncableForChannel": "mattermost_group_channel",
    "GetGroupSyncableForChannelId": "mattermost_group_channel",
    "PatchGroupSyncableForChannel": "mattermost_group_channel",
    "UnlinkGroupSyncableForChannel": "mattermost_group_channel",
    "LinkLdapGroup": "mattermost_ldap_group_link",
    "UnlinkLdapGroup": "mattermost_ldap_group_link",
    # content
    "CreatePost": "mattermost_post", "GetPost": "mattermost_post",
    "PatchPost": "mattermost_post", "DeletePost": "mattermost_post",
    "UpdatePost": "mattermost_post", "PinPost": "mattermost_post",
    "UnpinPost": "mattermost_post",
    "SaveReaction": "mattermost_reaction", "GetReactions": "mattermost_reaction",
    "DeleteReaction": "mattermost_reaction",
    "CreateEmoji": "mattermost_emoji", "GetEmoji": "mattermost_emoji",
    "DeleteEmoji": "mattermost_emoji",
    "CreateChannelBookmark": "mattermost_channel_bookmark",
    "UpdateChannelBookmark": "mattermost_channel_bookmark",
    "DeleteChannelBookmark": "mattermost_channel_bookmark",
    "ListChannelBookmarksForChannel": "mattermost_channel_bookmark",
    "UpdatePreferences": "mattermost_preference",
    "DeletePreferences": "mattermost_preference",
    "GetPreferencesByCategoryByName": "mattermost_preference",
    "CreateScheduledPost": "mattermost_scheduled_post",
    "UpdateScheduledPost": "mattermost_scheduled_post",
    "DeleteScheduledPost": "mattermost_scheduled_post",
    "GetUserScheduledPosts": "mattermost_scheduled_post",
    # the sidebar and the profile
    "CreateSidebarCategoryForTeamForUser": "mattermost_sidebar_category",
    "GetSidebarCategoryForTeamForUser": "mattermost_sidebar_category",
    "UpdateSidebarCategoryForTeamForUser": "mattermost_sidebar_category",
    "RemoveSidebarCategoryForTeamForUser": "mattermost_sidebar_category",
    "CreateCPAField": "mattermost_custom_profile_attribute",
    "PatchCPAField": "mattermost_custom_profile_attribute",
    "DeleteCPAField": "mattermost_custom_profile_attribute",
    "ListAllCPAFields": "mattermost_custom_profile_attribute",
    # images
    "SetTeamIcon": "mattermost_team_icon", "RemoveTeamIcon": "mattermost_team_icon",
    "SetProfileImage": "mattermost_user_profile_image",
    "SetDefaultProfileImage": "mattermost_user_profile_image",
    "UploadBrandImage": "mattermost_brand_image",
    "DeleteBrandImage": "mattermost_brand_image",
    # the system
    "GetConfig": "mattermost_config", "UpdateConfig": "mattermost_config",
    "PatchConfig": "mattermost_config",
    "UploadLicenseFile": "mattermost_license", "RemoveLicenseFile": "mattermost_license",
    "CreateTermsOfService": "mattermost_terms_of_service",
    "GetTermsOfService": "mattermost_terms_of_service",
    "GetChannelModerations": "mattermost_channel_moderation",
    "PatchChannelModerations": "mattermost_channel_moderation",
    "UploadPlugin": "mattermost_plugin", "InstallPluginFromUrl": "mattermost_plugin",
    "RemovePlugin": "mattermost_plugin", "EnablePlugin": "mattermost_plugin",
    "DisablePlugin": "mattermost_plugin", "GetPlugins": "mattermost_plugin",
    "CreateJob": "mattermost_job", "GetJob": "mattermost_job", "CancelJob": "mattermost_job",
    # invitations
    "InviteGuestsToTeam": "mattermost_guest_invitation",
    "InviteUsersToTeam": "mattermost_team_invitation",
    # federation and retention
    "CreateRemoteCluster": "mattermost_remote_cluster",
    "GetRemoteCluster": "mattermost_remote_cluster",
    "PatchRemoteCluster": "mattermost_remote_cluster",
    "DeleteRemoteCluster": "mattermost_remote_cluster",
    "InviteRemoteClusterToChannel": "mattermost_shared_channel_remote",
    "UninviteRemoteClusterToChannel": "mattermost_shared_channel_remote",
    "GetSharedChannelRemotesByRemoteCluster": "mattermost_shared_channel_remote",
    "CreateDataRetentionPolicy": "mattermost_data_retention_policy",
    "GetDataRetentionPolicyByID": "mattermost_data_retention_policy",
    "PatchDataRetentionPolicy": "mattermost_data_retention_policy",
    "DeleteDataRetentionPolicy": "mattermost_data_retention_policy",
    "GetTeamsForRetentionPolicy": "mattermost_data_retention_policy",
    "GetChannelsForRetentionPolicy": "mattermost_data_retention_policy",
}

DATASOURCE_OPERATIONS = {
    "GetAllTeams": "mattermost_teams", "GetTeamByName": "mattermost_team",
    "GetAllChannels": "mattermost_channels",
    "GetPublicChannelsForTeam": "mattermost_channels",
    "GetChannelByName": "mattermost_channel",
    "GetUsers": "mattermost_users", "GetUsersInTeam": "mattermost_users",
    "GetUserByUsername": "mattermost_user", "GetUserByEmail": "mattermost_user",
    "GetBots": "mattermost_bots",
    "GetSchemes": "mattermost_schemes",
    "GetAllRoles": "mattermost_roles",
    "GetGroups": "mattermost_groups",
    "GetEmojiList": "mattermost_emojis", "GetEmojiByName": "mattermost_emoji",
    "GetIncomingWebhooks": "mattermost_incoming_webhooks",
    "GetOutgoingWebhooks": "mattermost_outgoing_webhooks",
    "ListCommands": "mattermost_commands",
    "GetOAuthApps": "mattermost_oauth_apps",
    "GetPing": "mattermost_server",
    "GetClientLicense": "mattermost_license",
    "GetTeamMembers": "mattermost_team_members",
    "GetChannelMembers": "mattermost_channel_members",
    "GetPreferences": "mattermost_preferences",
    "GetPluginStatuses": "mattermost_plugins",
}

# --- everything else -----------------------------------------------------
#
# The rules below are tried in order. Each is (pattern, kind, reason), where
# the pattern matches an operation identifier or a path.

RULES = [
    # Things the provider does on the way to something else.

    (r"^Login$|^Logout$", "internal",
     "exchanged for a session token when the provider is configured with a "
     "username and password rather than a token"),

    # Conversation, not configuration.
    (r"^(Search|Autocomplete)", "not-configuration",
     "a search, which answers a question at the moment it is asked and has no "
     "state for a plan to converge on"),
    (r"search|autocomplete", "not-configuration",
     "a search, which answers a question at the moment it is asked and has no "
     "state for a plan to converge on"),
    (r"^(View|Mark|Set).*(Read|Unread|Viewed)|read$|/view$|unread", "not-configuration",
     "a read marker, which belongs to a person's session rather than to the "
     "configuration of the server"),
    (r"Typing|Status|CustomStatus|Presence", "not-configuration",
     "presence and status, which change by the second and belong to the person"),
    (r"Draft|Thread|Following|Acknowledgement|Reminder|Recap|Flagged|Burn|Reveal|"
     r"EditHistory|RestorePostVersion|MoveThread|Ephemeral|DoPostAction|Rewrite",
     "not-configuration",
     "part of using Mattermost rather than of setting it up"),
    (r"^/api/v4/actions/dialogs", "not-configuration",
     "the interactive dialog protocol, which an integration drives at runtime"),
    (r"^/api/v4/files|^/files/|Upload(Data|File)|^CreateUpload$|^GetUpload",
     "not-configuration",
     "file transfer, which belongs to the messages files are attached to"),
    (r"^/api/v4/cloud|hosted_customer|^/api/v4/ip_filtering", "not-configuration",
     "Mattermost Cloud billing and network policy, managed in the Cloud portal "
     "rather than by an administrator of the deployment"),
    (r"content_flagging", "not-configuration",
     "the content moderation queue, which reviewers work through post by post"),
    (r"^/api/v4/agents|llmservices|scheduled_recaps", "not-configuration",
     "the AI assistant, whose state is per-person and per-conversation"),
    (r"/views", "not-configuration",
     "saved channel views, which each person arranges for themselves"),
    (r"^/api/v4/websocket|^/manualtest|/oauth/intune|e2e/ai_bridge|^/api/v4/client_perf|"
     r"notify-admin|trigger-notify-admin|NotifyAdmin|SubmitPerformanceReport",
     "not-configuration",
     "not an administrative endpoint: a socket, a test fixture, or client telemetry"),
    (r"Invite|invite", "not-configuration",
     "sending or accepting an invitation on someone's behalf, which is an act rather "
     "than a state to converge on; the two invitations an administrator sends are "
     "resources, matched above"),

    # Real administrative endpoints the provider does not surface as
    # resources, but which anyone importing its client can call.
    (r"^/api/v4/(audits|logs|analytics|reports|usage|limits)|GetAudits|GetLogs|"
     r"PostLog|QueryLogs|DownloadSystemLogs",
     "client-only",
     "server telemetry, readable through the embedded Client4"),
    (r"^/api/v4/(compliance|exports|imports)", "client-only",
     "compliance exports and bulk import, which are long-running operations "
     "driven by mattermost_job and read through the embedded Client4"),
    (r"^/api/v4/(saml|ldap)/certificate|MigrateIdLdap|MigrateAuthTo|ResetSamlAuthData|"
     r"AddUserToGroupSyncables|GetSamlMetadata",
     "client-only",
     "identity provider plumbing: certificate uploads and one-off migrations, "
     "reachable through the embedded Client4"),
    (r"Test(Ldap|Elasticsearch|Email|S3Connection|SiteURL|FileStoreConnection|Notification)|"
     r"^/api/v4/(elasticsearch|email/test|file/|site_url/test|integrity|database/recycle|"
     r"caches/invalidate|restart|server_busy|redirect_location|image)|"
     r"PurgeElasticsearchIndexes|CheckIntegrity|DatabaseRecycle|InvalidateCaches|"
     r"RestartServer|SetServerBusy|ClearServerBusy|GetServerBusyExpires|ReloadConfig|"
     r"MigrateConfig|GetRedirectLocation|GetImageByUrl",
     "client-only",
     "operational commands an administrator runs by hand, reachable through the "
     "embedded Client4"),
    (r"^/api/v4/access_control", "client-only",
     "attribute-based access control policies, whose rules are CEL expressions "
     "rather than a shape Terraform can usefully diff; reachable through the "
     "embedded Client4"),
    (r"^/api/v4/properties", "client-only",
     "the generic property store beneath custom profile attributes, which "
     "mattermost_custom_profile_attribute covers for the one group that has a "
     "stable meaning"),
    (r"^/api/v4/remotecluster|sharedchannels", "client-only",
     "the rest of the connected-deployment protocol, which the two deployments "
     "speak to each other rather than an administrator driving"),
    (r"marketplace|plugins/(statuses|webapp|reattach)|DetachPlugin", "client-only",
     "the plugin marketplace and runtime, reachable through the embedded Client4"),
    (r"^/api/v4/(system|latest_version|trial-license|upgrade_to_enterprise|"
     r"license/(load_metric|preview)|notifications|terms_of_service|boards)|"
     r"GenerateSupportPacket|GetSupportedTimezone|GetNotices|MarkNoticesViewed|"
     r"CompleteOnboarding|GetOnboardingComplete|GetAppliedSchemaMigrations|"
     r"RequestTrialLicense|GetPrevTrialLicense|GetLatestVersion|CreateBoard",
     "client-only",
     "server metadata and one-off administrative actions, reachable through the "
     "embedded Client4"),
    (r"^/api/v4/cluster|GetClusterStatus", "client-only",
     "high-availability cluster status, reachable through the embedded Client4"),
    (r"Session|Device|revoke", "client-only",
     "session management, which is an act on a live login rather than a state "
     "to declare"),
    (r"^/api/v4/permissions/ancillary|GetAncillaryPermissionsPost", "client-only",
     "a helper that expands a permission into the ones it implies, used when "
     "building a role's permission set"),
    (r"oauth-authorization-server|RegisterOAuthClient|GetOAuthAppInfo|"
     r"GetAuthorizedOAuthAppsForUser|RegenerateOAuthAppSecret|ValidateOutgoingOAuthConnection",
     "client-only",
     "the OAuth protocol surface around the applications mattermost_oauth_app "
     "declares"),
    (r"RegenCommandToken|RegenOutgoingHookToken|RegenerateTeamInviteId|"
     r"GenerateMfaSecret|UpdateUserMfa|resetPasswordFailedAttempts|"
     r"ResetPassword|SendPasswordResetEmail|VerifyUserEmail|SendVerificationEmail|"
     r"RegisterTermsOfServiceAction|GetUserTermsOfService|GetUserAudits|"
     r"ConvertUserToBot|ConvertBotToUser|ConvertGroupMessageToChannel",
     "client-only",
     "an act on an existing object rather than a state to declare: rotating a "
     "secret, resetting a password, converting one kind of account into another"),
    (r"Ids$|ByIds|ByNames|Usernames|GetKnownUsers|auth_data|invalid_emails|"
     r"group_channels|Stats|Count|Timezones|MembersMinusGroupMembers|"
     r"member_counts_by_group|common_teams|GetGroupStats|RestoreGroup|"
     r"GetGroupsBy|GetGroupsAssociated|GetLdapGroups|SyncLdap|"
     r"GetDataRetentionPolic|GetChannelPoliciesForUser|GetTeamPoliciesForUser|"
     r"RemoveTeamsFromRetentionPolicy|RemoveChannelsFromRetentionPolicy|"
     r"AddTeamsToRetentionPolicy|AddChannelsToRetentionPolicy",
     "client-only",
     "a bulk or derived read the provider has no need of, reachable through the "
     "embedded Client4"),
    (r"Restore|restore|Deleted|deleted|Permanent|permanent", "client-only",
     "restoring or erasing an archived object, which Terraform expresses by "
     "creating or destroying the resource instead"),
    (r"UpdateChannel$|PatchTeam$|SetChannelMembers|AddTeamMembers|"
     r"UpdateChannelRoles|UpdateTeamMemberRoles|"
     r"UpdateSidebarCategoriesForTeamForUser|UpdateSidebarCategoryOrderForTeamForUser|"
     r"UpdateChannelBookmarkSortOrder|MoveChannel|RotateUserAccessToken",
     "client-only",
     "a second way to do something a resource already does: a whole-object "
     "write where the provider uses the patch, a bulk write where it works one "
     "at a time, or an ordering call the resource's own attributes cover"),
    (r"CreateDirectChannel|CreateGroupChannel", "not-configuration",
     "a direct or group message, which is created from the people in it and "
     "has no name to declare"),
    (r"ExecuteCommand", "not-configuration",
     "running a slash command, which is an act rather than a state"),
    (r"UpdateChannelMemberAutotranslation", "not-configuration",
     "a per-person translation preference, set from the client"),
    (r"PatchCPAValues|PatchCPAValuesForUser", "not-configuration",
     "the values people put in their own profile fields, which belong to them "
     "rather than to the configuration"),
    (r"TeamExists", "client-only",
     "an existence check, which the mattermost_team data source subsumes"),
    (r"DownloadJob", "client-only",
     "downloading a finished job's output, reachable through the embedded "
     "Client4"),
    (r"AuditLogCertificate", "client-only",
     "the audit log's TLS client certificate, reachable through the embedded "
     "Client4"),
    (r"LoginByCwsToken|LoginWithDesktopToken|LoginSSOCodeExchange|SwitchAccountType",
     "not-configuration",
     "an alternative sign-in flow, driven by a client rather than by an "
     "administrator"),
    (r"^Get|^List", "client-only",
     "a read the provider does not surface, reachable through the embedded "
     "Client4"),
]


def as_targets(value):
    """Render one target or several as the comma-separated form stored."""
    if isinstance(value, str):
        return value

    return ", ".join(value)


def classify(row):
    """Return the class and reason for one operation."""
    op = row["op"]

    # An endpoint may back more than one resource or data source, so a target
    # is rendered as a comma-separated list.
    if op in RESOURCE_OPERATIONS:
        return "resource", as_targets(RESOURCE_OPERATIONS[op]), ""
    if op in DATASOURCE_OPERATIONS:
        return "datasource", as_targets(DATASOURCE_OPERATIONS[op]), ""

    # A rule's pattern is tried against the operation identifier and against
    # the path separately, so that a pattern anchored to a path prefix is not
    # defeated by the identifier sitting in front of it.
    for pattern, kind, reason in RULES:
        if re.search(pattern, op) or re.search(pattern, row["path"]):
            return kind, "", reason

    return None, "", ""


def main():
    here = os.path.dirname(os.path.abspath(__file__))

    with open(os.path.join(here, "endpoints.json"), encoding="utf-8") as handle:
        rows = json.load(handle)

    out = {}
    unclassified = []

    for row in rows:
        kind, target, reason = classify(row)
        key = f"{row['method']} {row['path']}"

        if kind is None:
            unclassified.append(key)
            continue

        entry = {"kind": kind, "op": row["op"]}
        if target:
            entry["target"] = target
        if reason:
            entry["reason"] = reason
        out[key] = entry

    with open(os.path.join(here, "classification.json"), "w", encoding="utf-8") as handle:
        json.dump(out, handle, indent=1, sort_keys=True)
        handle.write("\n")

    if unclassified:
        print(f"{len(unclassified)} operation(s) no rule matched:", file=sys.stderr)
        for key in sorted(unclassified):
            print(f"  {key}", file=sys.stderr)

        return 1

    print(f"classified {len(out)} operations")

    return 0


if __name__ == "__main__":
    sys.exit(main())
