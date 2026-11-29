// Package api is the external HTTP/WebSocket edge of the system. Endpoints
// are declared by route groups (one per workflow) and registered by Server,
// which wraps every route with the observability its transport shape needs.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	apibudget "github.com/diegobermudez03/playhoot/api/budget"
	apiclienttelemetry "github.com/diegobermudez03/playhoot/api/clienttelemetry"
	apicompliance "github.com/diegobermudez03/playhoot/api/compliance"
	apidiscovery "github.com/diegobermudez03/playhoot/api/discovery"
	apigames "github.com/diegobermudez03/playhoot/api/games"
	"github.com/diegobermudez03/playhoot/api/geolocation"
	apiidentity "github.com/diegobermudez03/playhoot/api/identity"
	"github.com/diegobermudez03/playhoot/api/internal/cors"
	"github.com/diegobermudez03/playhoot/api/internal/live"
	"github.com/diegobermudez03/playhoot/api/internal/routing"
	"github.com/diegobermudez03/playhoot/api/internal/throttle"
	"github.com/diegobermudez03/playhoot/api/internal/wsx"
	apimcp "github.com/diegobermudez03/playhoot/api/mcp"
	apime "github.com/diegobermudez03/playhoot/api/me"
	apimoderation "github.com/diegobermudez03/playhoot/api/moderation"
	apinotifications "github.com/diegobermudez03/playhoot/api/notifications"
	apioauth "github.com/diegobermudez03/playhoot/api/oauth"
	apiplan "github.com/diegobermudez03/playhoot/api/plan"
	apiplay "github.com/diegobermudez03/playhoot/api/play"
	apiqueues "github.com/diegobermudez03/playhoot/api/queues"
	apisecondfactor "github.com/diegobermudez03/playhoot/api/secondfactor"
	"github.com/diegobermudez03/playhoot/logging"
	"github.com/diegobermudez03/playhoot/orchestrator/marketgate"
)

// routeGroup exposes one workflow/feature's endpoints, split by transport
// shape. Either method may return an empty slice.
type routeGroup interface {
	RESTRoutes() []routing.Route
	WebSocketRoutes() []routing.Route
}

// Server composes every route group into one HTTP handler.
type Server struct {
	mux  *http.ServeMux
	live *live.Controller
}

// Config tunes this instance's API edge.
type Config struct {
	// CORSAllowedOrigins are the browser origins whose pages may call the
	// REST routes, and WebSocketAllowedOrigins those that may open live
	// connections besides the server's own, both as ParseAllowedOrigins
	// returns them.
	CORSAllowedOrigins      []string
	WebSocketAllowedOrigins []string
	// TrustedProxyHops is how many proxies in front of the server append the
	// client address to X-Forwarded-For; 0 trusts none.
	TrustedProxyHops int
	// MaxLiveConnections bounds this instance's live connections; 0 takes the
	// default.
	MaxLiveConnections int
	// Locator answers the approximate country of a client address, for the
	// market-and-age gates. Nil never knows one, which the gates read as
	// unknown and let through.
	Locator geolocation.Locator
}

// ParseAllowedOrigins parses a comma-separated list of browser origins, such
// as "https://play.example.com,http://localhost:5173", or "*" alone for any
// origin. Empty allows none besides the server's own.
func ParseAllowedOrigins(raw string) ([]string, error) {
	return cors.ParseOrigins(raw)
}

// NewServer constructs a Server exposing every route group's endpoints.
func NewServer(authorizer authorizer, guests guestCreator, operations operationLister, refreshes credentialRefresher, sessionEnder sessionEnder, displayNames displayNameSetter, logins Logins, emailLogins EmailLogins, methods Methods, me Me, sessionCreator sessionCreator, owners ownerLocator, admins adminAttacher, players playerAttacher, joinCodes joinCodeResolver, market *marketgate.Gate, games Games, ai AI, queues Queues, secondFactor secondFactor, compliance Compliance, moderation Moderation, discovery Discovery, plan Plan, budget Budget, notifications apinotifications.Dependencies, config Config) *Server {
	mux := http.NewServeMux()
	liveConnections := live.New(config.MaxLiveConnections)
	geo := geolocation.Resolver{Locator: config.Locator}
	gamesHandler := apigames.NewHandler(authorizer, games.Creator, games.Editor, games.Reader, games.AILinks, games.Cards, games.Reader, geo)
	apiBase := strings.TrimRight(games.AILinks.PublicBaseURL, "/")
	guide := strings.TrimRight(games.AILinks.PublicWebBaseURL, "/") + "/docs/sdk/v1/index.md"
	groups := []routeGroup{
		apiidentity.NewHandler(guests, operations, refreshes, sessionEnder, displayNames, authorizer, apiidentity.Logins{
			Starter: logins.Starter, Callbacks: logins.Callbacks, Completer: logins.Completer, Linker: logins.Linker,
			Providers: logins.Providers, LocalPages: logins.LocalPages, CompleteURL: logins.CompleteURL,
		}, apiidentity.EmailLogins{
			Starter: emailLogins.Starter, Completer: emailLogins.Completer, Linker: emailLogins.Linker,
		}, apiidentity.Methods{Reader: methods.Reader, Remover: methods.Remover}),
		apime.NewHandler(authorizer, apime.Dependencies{Data: me.Data, Modes: me.Modes, Languages: me.Languages, Deletion: me.Deletion}),
		apiclienttelemetry.NewHandler(authorizer),
		apiplay.NewHandler(authorizer, sessionCreator, owners, admins, players, joinCodes, games.Previews, liveConnections, market, geo, wsx.OriginPatterns(config.WebSocketAllowedOrigins)),
		gamesHandler,
		apioauth.NewHandler(authorizer, ai.Server, apioauth.Config{Issuer: apiBase, Resource: apiBase + mcpPath, Documentation: guide}),
		apiqueues.NewHandler(authorizer, queues.Reader, queues.Manager),
		apisecondfactor.NewHandler(authorizer, secondFactor),
		apicompliance.NewHandler(authorizer, compliance.Declarations, compliance.Acceptances, compliance.MarketRules, compliance.Texts, compliance.Requirements),
		apidiscovery.NewHandler(authorizer, discovery.Catalog, discovery.TaxonomyReads, discovery.TaxonomyChanges, discovery.Featured),
		apimoderation.NewHandler(authorizer, moderation.Queue, moderation.Decider, moderation.Games),
		apiplan.NewHandler(authorizer, plan.FreeLimits),
		apibudget.NewHandler(authorizer, budget.Status, budget.Controls),
		apinotifications.NewHandler(authorizer, notifications),
		apimcp.NewHandler(ai.Server, gamesHandler, apimcp.Config{ResourceMetadataURL: apiBase + "/.well-known/oauth-protected-resource" + mcpPath, GuideURL: guide}),
	}
	clients := throttle.ClientAddress{TrustedProxies: config.TrustedProxyHops}
	crossOrigin := cors.NewPolicy(config.CORSAllowedOrigins)
	var restRoutes, wsRoutes []routing.Route
	for _, group := range groups {
		restRoutes = append(restRoutes, group.RESTRoutes()...)
		wsRoutes = append(wsRoutes, group.WebSocketRoutes()...)
	}
	preflights := preflightRoutes(restRoutes, crossOrigin)

	var restRequestMetrics, aiRequestMetrics, authoringRequestMetrics, adminRequestMetrics, preflightMetrics *requestMetrics
	var handshakeMetrics *handshakeMetrics
	if len(restRoutes) > 0 {
		var patterns, aiPatterns, authoringPatterns, adminPatterns []string
		for _, route := range restRoutes {
			switch {
			case aiRoute(route.Pattern):
				aiPatterns = append(aiPatterns, route.Pattern)
			case authoringRoute(route.Pattern):
				authoringPatterns = append(authoringPatterns, route.Pattern)
			case adminRoute(route.Pattern):
				adminPatterns = append(adminPatterns, route.Pattern)
			default:
				patterns = append(patterns, route.Pattern)
			}
		}
		restRequestMetrics = newRESTMetrics(patterns)
		if len(aiPatterns) > 0 {
			aiRequestMetrics = newAIMetrics(aiPatterns)
		}
		if len(authoringPatterns) > 0 {
			authoringRequestMetrics = newAuthoringMetrics(authoringPatterns)
		}
		if len(adminPatterns) > 0 {
			adminRequestMetrics = newAdminMetrics(adminPatterns)
		}
		preflightPatterns := make([]string, len(preflights))
		for i, route := range preflights {
			preflightPatterns[i] = route.Pattern
		}
		preflightMetrics = newPreflightMetrics(preflightPatterns)
	}
	if len(wsRoutes) > 0 {
		patterns := make([]string, len(wsRoutes))
		for i, route := range wsRoutes {
			patterns[i] = route.Pattern
		}
		handshakeMetrics = newHandshakeMetrics(patterns)
	}

	for _, route := range restRoutes {
		// Observability goes first (outermost), so it sees every
		// request/response regardless of what a route-specific
		// middleware does to it; CORS next, so a page can read every
		// refusal too.
		measured := restRequestMetrics
		switch {
		case aiRoute(route.Pattern):
			measured = aiRequestMetrics
		case authoringRoute(route.Pattern):
			measured = authoringRequestMetrics
		case adminRoute(route.Pattern):
			measured = adminRequestMetrics
		}
		mux.HandleFunc(route.Pattern, chain(routeMiddlewares(route, clients, restObservability(route.Pattern, measured), crossOrigin.Responses()), route.Handler))
	}
	for _, route := range preflights {
		// Preflights are not rate limited: a browser sends one before the
		// request it guards, and refusing it would refuse that request.
		mux.HandleFunc(route.Pattern, restObservability(route.Pattern, preflightMetrics)(route.Handler))
	}
	for _, route := range wsRoutes {
		mux.HandleFunc(route.Pattern, chain(routeMiddlewares(route, clients, wsObservability(route.Pattern, handshakeMetrics)), route.Handler))
	}
	return &Server{mux: mux, live: liveConnections}
}

// routeMiddlewares are what a request to route passes through, in order:
// the edge's own (observability first), the route's authorization, rate
// limiting, then the route's own middlewares. Limiting after authorization
// limits a caller as a user.
func routeMiddlewares(route routing.Route, clients throttle.ClientAddress, edge ...routing.Middleware) []routing.Middleware {
	limits := throttle.DefaultLimits
	if route.Limits != nil {
		limits = *route.Limits
	}
	mws := append([]routing.Middleware{}, edge...)
	mws = append(mws, noteClientAddress(clients))
	if route.Authorization != nil {
		mws = append(mws, route.Authorization)
	}
	mws = append(mws, throttle.Requests(limits, clients, time.Now, route.RefuseLimit))
	return append(mws, route.Middlewares...)
}

// noteClientAddress puts the address the request came from in its context,
// where the handlers that need an approximate country read it from. The
// locator itself is never asked unless one of them asks.
func noteClientAddress(clients throttle.ClientAddress) routing.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r.WithContext(geolocation.WithClientAddress(r.Context(), clients.Of(r))))
		}
	}
}

// preflightRoutes answer the CORS preflight of every path of routes, allowing
// the methods routes declare for it.
func preflightRoutes(routes []routing.Route, policy cors.Policy) []routing.Route {
	var paths []string
	methods := make(map[string][]string)
	for _, route := range routes {
		method, path, found := strings.Cut(route.Pattern, " ")
		if !found {
			continue
		}
		if _, known := methods[path]; !known {
			paths = append(paths, path)
		}
		methods[path] = append(methods[path], method)
	}
	preflights := make([]routing.Route, len(paths))
	for i, path := range paths {
		preflights[i] = routing.Route{Pattern: http.MethodOptions + " " + path, Handler: policy.Preflight(methods[path])}
	}
	return preflights
}

// restObservability starts and flushes the request log of every REST route
// and records its request count and duration, so handlers never do either.
func restObservability(pattern string, requestMetrics *requestMetrics) routing.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx := logging.Start(r.Context())
			defer logging.FinishRequestLog(ctx, slog.Default(), pattern)

			started := requestMetrics.now()
			recorder := newStatusRecorder(w)
			next(recorder, r.WithContext(ctx))
			requestMetrics.record(ctx, pattern, recorder.status, requestMetrics.now().Sub(started))
		}
	}
}

// wsObservability starts and flushes the request log of a WebSocket route's
// handshake and records how it ended (101 when upgraded), which of the edge's
// limits refused it, if one did, and how long it took. Handlers return once
// the connection is admitted and running; the connection logs and measures
// its own life.
func wsObservability(pattern string, handshakeMetrics *handshakeMetrics) routing.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx := logging.Start(r.Context())
			defer logging.FinishRequestLog(ctx, slog.Default(), pattern)
			ctx, limitRefusal := routing.WithLimitRefusalNote(ctx)

			started := handshakeMetrics.now()
			// The recorder unwraps to the real writer, so the upgrade can
			// still hijack the connection.
			recorder := newStatusRecorder(w)
			next(recorder, r.WithContext(ctx))
			handshakeMetrics.record(ctx, pattern, recorder.status, limitRefusal(), handshakeMetrics.now().Sub(started))
		}
	}
}

// chain wraps final in mws, mws[0] outermost, so the list reads in the order
// a request passes through it.
func chain(mws []routing.Middleware, final http.HandlerFunc) http.HandlerFunc {
	for i := len(mws) - 1; i >= 0; i-- {
		final = mws[i](final)
	}
	return final
}

// Shutdown closes every live connection and waits for them until ctx is done.
// Call it after the HTTP server stopped accepting requests.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.live.Shutdown(ctx)
}

// Routes returns Server's HTTP handler.
func (s *Server) Routes() http.Handler {
	return s.mux
}
