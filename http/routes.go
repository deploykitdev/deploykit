package http

import (
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/deploykitdev/deploykit"
)

func newHandler(
	logger *slog.Logger,
	cookie sessionCookie,
	proxies []netip.Prefix,
	proxyHops int,
	loginLimit deploykit.Limit,
	dist fs.FS,
	sessions deploykit.SessionService,
	tokens deploykit.AccessTokenService,
	deviceLogins deploykit.DeviceLoginService,
	logins deploykit.LoginService,
	signups deploykit.SignupService,
	users deploykit.UserService,
	credentials deploykit.CredentialService,
	avatars deploykit.AvatarService,
	organizations deploykit.OrganizationService,
	members deploykit.MemberService,
	connections deploykit.ConnectionService,
	servers deploykit.ServerService,
	clouds deploykit.CloudService,
	agents deploykit.AgentService,
	metrics deploykit.MetricService,
	jobs deploykit.JobService,
	catalog deploykit.CatalogService,
	apps deploykit.AppService,
	deployments deploykit.DeploymentService,
	deployer deploykit.DeployService,
	limiter deploykit.RateLimiter,
	publicFiles, privateFiles deploykit.FileStorage,
	signer *deploykit.FileURLSigner,
	agentHandler http.Handler,
	agent AgentRelease,
) http.Handler {
	mux := http.NewServeMux()
	addRoutes(mux, logger, cookie, loginLimit, dist, sessions, tokens, deviceLogins, logins, signups, users, credentials, avatars, organizations, members, connections, servers, clouds, agents, metrics, jobs, catalog, apps, deployments, deployer, limiter, publicFiles, privateFiles, signer, agentHandler, agent)

	var h http.Handler = mux
	h = withClient(logger, proxies, proxyHops, h)
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(handleCrossOriginDenied(logger))
	h = csrf.Handler(h)
	h = recoverPanics(logger, h)
	h = logRequests(logger, h)
	return h
}

func addRoutes(
	mux *http.ServeMux,
	logger *slog.Logger,
	cookie sessionCookie,
	loginLimit deploykit.Limit,
	dist fs.FS,
	sessions deploykit.SessionService,
	tokens deploykit.AccessTokenService,
	deviceLogins deploykit.DeviceLoginService,
	logins deploykit.LoginService,
	signups deploykit.SignupService,
	users deploykit.UserService,
	credentials deploykit.CredentialService,
	avatars deploykit.AvatarService,
	organizations deploykit.OrganizationService,
	members deploykit.MemberService,
	connections deploykit.ConnectionService,
	servers deploykit.ServerService,
	clouds deploykit.CloudService,
	agents deploykit.AgentService,
	metrics deploykit.MetricService,
	jobs deploykit.JobService,
	catalog deploykit.CatalogService,
	apps deploykit.AppService,
	deployments deploykit.DeploymentService,
	deployer deploykit.DeployService,
	limiter deploykit.RateLimiter,
	publicFiles, privateFiles deploykit.FileStorage,
	signer *deploykit.FileURLSigner,
	agentHandler http.Handler,
	agent AgentRelease,
) {
	mux.Handle("GET /healthz", handleHealthz())

	api := http.NewServeMux()
	mux.Handle("/api/", authenticate(logger, cookie, sessions, tokens, api))
	api.Handle("POST /api/session", limitRequests(logger, limiter, "login", loginLimit, handleSessionCreate(logger, cookie, logins)))
	api.Handle("GET /api/session", requireSession(logger, handleSessionView(logger)))
	api.Handle("DELETE /api/session", requireSession(logger, handleSessionDelete(logger, cookie, sessions)))
	api.Handle("POST /api/session/confirm", requireSession(logger, handleSessionConfirm(logger, credentials)))

	api.Handle("GET /api/sessions", requireSession(logger, handleSessionIndex(logger, sessions)))
	api.Handle("DELETE /api/sessions", requireSession(logger, handleSessionRevokeOthers(logger, sessions)))
	api.Handle("DELETE /api/sessions/{id}", requireSession(logger, handleSessionRevoke(logger, cookie, sessions)))

	api.Handle("GET /api/tokens", requireSession(logger, handleAccessTokenIndex(logger, tokens)))
	api.Handle("POST /api/tokens", requireConfirmed(logger, handleAccessTokenCreate(logger, tokens)))
	api.Handle("DELETE /api/tokens/{id}", requireSession(logger, handleAccessTokenDelete(logger, tokens)))

	api.Handle("DELETE /api/token", requireAuth(logger, handleCurrentAccessTokenDelete(logger, tokens)))

	api.Handle("POST /api/device-logins", limitRequests(logger, limiter, "device-start", deviceStartLimit, handleDeviceLoginCreate(logger, deviceLogins)))
	api.Handle("POST /api/device-logins/collect", limitRequests(logger, limiter, "device-collect", deviceCollectLimit, handleDeviceLoginCollect(logger, deviceLogins)))
	api.Handle("POST /api/device-logins/lookup", requireSession(logger, limitDeviceCodes(logger, limiter, handleDeviceLoginLookup(logger, deviceLogins))))
	api.Handle("POST /api/device-logins/approve", requireConfirmed(logger, limitDeviceCodes(logger, limiter, handleDeviceLoginApprove(logger, deviceLogins))))
	api.Handle("POST /api/device-logins/refuse", requireSession(logger, limitDeviceCodes(logger, limiter, handleDeviceLoginRefuse(logger, deviceLogins))))

	api.Handle("POST /api/users", limitRequests(logger, limiter, "signup", loginLimit, handleUserCreate(logger, cookie, signups)))
	api.Handle("GET /api/signup", handleSignupView(logger, signups))

	api.Handle("GET /api/user", requireAuth(logger, handleUserView(logger)))
	api.Handle("PATCH /api/user", requireAuth(logger, handleUserUpdate(logger, users)))
	api.Handle("PUT /api/user/email", requireConfirmed(logger, handleUserEmailUpdate(logger, users)))
	api.Handle("PUT /api/user/password", requireConfirmed(logger, handleUserPasswordUpdate(logger, credentials)))
	api.Handle("PUT /api/user/avatar", requireAuth(logger, handleUserAvatarUpdate(logger, avatars)))
	api.Handle("DELETE /api/user/avatar", requireAuth(logger, handleUserAvatarDelete(logger, avatars)))

	api.Handle("GET /api/organizations", requireAuth(logger, handleOrganizationIndex(logger, organizations)))
	api.Handle("POST /api/organizations", requireAuth(logger, handleOrganizationCreate(logger, organizations)))

	api.Handle("GET /api/providers", requireAuth(logger, handleProviderIndex(logger, clouds)))
	api.Handle("GET /api/agent", requireAuth(logger, handleAgentView(logger, agent)))

	api.Handle("GET /api/catalog", requireAuth(logger, handleCatalogView(logger, catalog)))
	api.Handle("GET /api/catalog/{template}", requireAuth(logger, handleTemplateView(logger, catalog)))
	api.Handle("GET /api/catalog/{template}/logo", requireAuth(logger, handleTemplateLogoView(logger, catalog, lightLogo)))
	api.Handle("GET /api/catalog/{template}/logo-dark", requireAuth(logger, handleTemplateLogoView(logger, catalog, darkLogo)))

	organization := http.NewServeMux()
	api.Handle("/api/organizations/{organization}", requireAuth(logger, requireMember(logger, members, organization)))
	api.Handle("/api/organizations/{organization}/", requireAuth(logger, requireMember(logger, members, organization)))
	organization.Handle("GET /api/organizations/{organization}", handleOrganizationView(logger, organizations))
	organization.Handle("PATCH /api/organizations/{organization}", handleOrganizationUpdate(logger, organizations))
	organization.Handle("GET /api/organizations/{organization}/members", handleMemberIndex(logger, members))
	organization.Handle("PATCH /api/organizations/{organization}/members/{member}", handleMemberUpdate(logger, members))
	organization.Handle("DELETE /api/organizations/{organization}/members/{member}", handleMemberDelete(logger, members))
	organization.Handle("GET /api/organizations/{organization}/connections", handleConnectionIndex(logger, connections))
	organization.Handle("POST /api/organizations/{organization}/connections", handleConnectionCreate(logger, clouds))
	organization.Handle("GET /api/organizations/{organization}/connections/{connection}", handleConnectionView(logger, connections))
	organization.Handle("PATCH /api/organizations/{organization}/connections/{connection}", handleConnectionUpdate(logger, clouds))
	organization.Handle("DELETE /api/organizations/{organization}/connections/{connection}", handleConnectionDelete(logger, connections))
	organization.Handle("GET /api/organizations/{organization}/connections/{connection}/server-options", handleServerOptionsView(logger, clouds))
	organization.Handle("GET /api/organizations/{organization}/servers", handleServerIndex(logger, servers))
	organization.Handle("POST /api/organizations/{organization}/servers", handleServerCreate(logger, clouds, agents))
	organization.Handle("GET /api/organizations/{organization}/servers/{server}", handleServerView(logger, servers))
	organization.Handle("PATCH /api/organizations/{organization}/servers/{server}", handleServerUpdate(logger, clouds))
	organization.Handle("DELETE /api/organizations/{organization}/servers/{server}", handleServerDelete(logger, clouds))
	organization.Handle("POST /api/organizations/{organization}/servers/{server}/forget", handleServerForget(logger, clouds))
	organization.Handle("POST /api/organizations/{organization}/servers/{server}/join", handleServerJoinCreate(logger, agents))
	organization.Handle("POST /api/organizations/{organization}/servers/{server}/upgrade", handleServerUpgrade(logger, agents))
	organization.Handle("GET /api/organizations/{organization}/servers/{server}/agent", handleServerAgentView(logger, agents))
	organization.Handle("GET /api/organizations/{organization}/servers/{server}/metrics", handleServerMetricsView(logger, agents, metrics))
	organization.Handle("GET /api/organizations/{organization}/servers/{server}/upkeep", handleServerUpkeepView(logger, agents))
	organization.Handle("POST /api/organizations/{organization}/servers/{server}/updates", handleServerUpdatesInstall(logger, agents))
	organization.Handle("POST /api/organizations/{organization}/servers/{server}/reboot", handleServerReboot(logger, agents))
	organization.Handle("GET /api/organizations/{organization}/servers/{server}/jobs", handleServerJobIndex(logger, servers, jobs))
	organization.Handle("GET /api/organizations/{organization}/jobs/{job}", handleJobView(logger, jobs))
	organization.Handle("GET /api/organizations/{organization}/apps", handleAppIndex(logger, apps, deployer))
	organization.Handle("POST /api/organizations/{organization}/apps", handleAppCreate(logger, deployer))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}", handleAppView(logger, apps, deployer))
	organization.Handle("PATCH /api/organizations/{organization}/apps/{app}", handleAppUpdate(logger, deployer))
	organization.Handle("DELETE /api/organizations/{organization}/apps/{app}", handleAppDelete(logger, deployer))
	organization.Handle("POST /api/organizations/{organization}/apps/{app}/forget", handleAppForget(logger, apps))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}/settings", handleAppSettingsView(logger, apps, deployments))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}/first-steps", handleAppFirstStepsView(logger, apps, deployments))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}/logs", handleAppLogsView(logger, apps, agents))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}/deployments", handleDeploymentIndex(logger, apps, deployments))
	organization.Handle("POST /api/organizations/{organization}/apps/{app}/deployments", handleDeploymentCreate(logger, deployer))
	organization.Handle("GET /api/organizations/{organization}/apps/{app}/deployments/{deployment}", handleDeploymentView(logger, apps, deployments))
	organization.Handle("/api/", handleNotFound(logger))

	api.Handle("/api/", handleNotFound(logger))

	if publicFiles != nil {
		mux.Handle("GET "+PublicFilesPath+"/{key...}", handlePublicFileView(logger, publicFiles))
	}
	if privateFiles != nil {
		mux.Handle("GET "+PrivateFilesPath+"/{key...}", handlePrivateFileView(logger, privateFiles, signer))
	}
	mux.Handle("/storage/", handleNotFound(logger))

	if agentHandler != nil {
		mux.Handle("/agent/v1/", agentHandler)
	}

	mux.Handle("/", handleUI(logger, dist))
}
