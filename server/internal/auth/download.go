package auth

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"configflow/internal/convert"
	"configflow/internal/httpx"
	"configflow/internal/lifecycle"
	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/store"
	"configflow/internal/weburl"
)

// DownloadKind declares which resource a configuration download delivers.
type DownloadKind int

// Download targets without an explicit profile policy require unrestricted access.
const (
	CombinedSubscriptions DownloadKind = iota
	ProfileConfiguration
	SubscriptionProvider
	AggregationProvider
)

// Download holds the authorized rendering inputs, all from one generation.
type Download struct {
	Config *model.Config
	Head   *store.Head
}

const legacyDownloadChallenge = "auth.legacyDownloadChallenge"

var errDownloadDenied = errors.New("download not authorized")

func denyDownload(c *httpx.Ctx) *httpx.Response {
	c.ProfileID = "" // Do not expose profile existence in X-ConfigFlow-Profile.
	if message, ok := c.Get(legacyDownloadChallenge); ok {
		return httpx.Message(401, false, message.(string))
	}
	return httpx.Message(401, false, invalidOrMissingMsg)
}

// RegisterDownload mounts a self-authenticating GET. Scoped credentials resolve
// only the ordinary generated configuration, with no extra resource roots.
func RegisterDownload(router *httpx.Router, path, endpoint string, r *repo.Repository, kind DownloadKind, render func(*httpx.Ctx, Download) (*httpx.Response, error)) {
	route := router.GET(path, endpoint, func(c *httpx.Ctx) (*httpx.Response, error) {
		if r == nil {
			return nil, errors.New("auth: download repository is nil")
		}
		var scopedToken string
		var otherTokens []string
		var profileURL bool
		cfg, head, err := r.ConfigAtWithRoots(lifecycle.Detach(c.Context()), c.ProfileID, func(settings *model.SystemConfig) (repo.ResourceRoots, error) {
			result, err := ValidateSystemTokenOrJWT(c, r, &model.System{SystemConfig: *settings})
			if err != nil {
				return nil, err
			}
			if result.Valid {
				if _, requiresScoped := c.Get(legacyDownloadChallenge); requiresScoped {
					return nil, errDownloadDenied
				}
				// A login or internal call can open a shared URL and receive the
				// main-credential version. That response must not be cached at the shared URL.
				if candidate, ok := c.Arg("token"); ok && IsTokenWithinLength(candidate) {
					profileURL = matchedProfile(settings, candidate) != ""
				}
				switch kind {
				case CombinedSubscriptions:
					return repo.ResourceRoots{"subscriptions": nil}, nil
				case SubscriptionProvider:
					return repo.ResourceRoots{"subscriptions": {c.Param("sub_id")}}, nil
				case AggregationProvider:
					return repo.ResourceRoots{"subscription_aggregations": {c.Param("agg_id")}}, nil
				}
				return nil, nil
			}
			if result.profileID == "" || result.profileID != c.ProfileID {
				return nil, errDownloadDenied
			}
			switch kind {
			case ProfileConfiguration, SubscriptionProvider, AggregationProvider:
				scopedToken, _ = settings.ProfileTokens.Get(result.profileID)
				otherTokens = append(otherTokens, settings.ConfigToken)
				for id, token := range settings.ProfileTokens.All() {
					if id != result.profileID {
						otherTokens = append(otherTokens, token)
					}
				}
				return nil, nil
			}
			return nil, errDownloadDenied
		})
		if errors.Is(err, errDownloadDenied) {
			return denyDownload(c), nil
		}
		if err != nil {
			return nil, err
		}
		if scopedToken != "" {
			if kind == SubscriptionProvider && !convert.ReferencesProvider(c.Context(), cfg, "subscription", c.Param("sub_id")) ||
				kind == AggregationProvider && !convert.ReferencesProvider(c.Context(), cfg, "aggregation", c.Param("agg_id")) {
				return denyDownload(c), nil
			}
			cfg.SystemConfig.ConfigToken = scopedToken
			c.SetContext(context.WithValue(c.Context(), profileDownloadKey{}, true))
		}
		response, err := render(c, Download{Config: cfg, Head: head})
		if err == nil && response != nil {
			if scopedToken != "" {
				replaceEmbeddedTokens(response, scopedToken, otherTokens)
			}
			if profileURL || scopedToken != "" {
				response.NoStore()
			}
		}
		return response, err
	})
	// The two legacy provider URLs require login for unrestricted access.
	// Only an explicitly registered provider may substitute a profile token.
	if kind == SubscriptionProvider || kind == AggregationProvider {
		route.OnLoginChallenge = func(c *httpx.Ctx, message string) (*httpx.Response, error) {
			if candidate, _ := c.Arg("token"); candidate != "" && (c.Method() == "GET" || c.Method() == "HEAD") {
				result, err := ValidateSystemTokenOrJWT(c, r, nil)
				if err != nil {
					return nil, err
				}
				if result.profileID != "" {
					c.Set(legacyDownloadChallenge, message)
					return nil, nil
				}
			}
			return httpx.Message(401, false, message), nil
		}
	}
	route.OnProfileError = func(c *httpx.Ctx, cause error) (*httpx.Response, error) {
		if !errors.Is(cause, repo.ErrNotFound) && !errors.Is(cause, repo.ErrValidation) {
			return nil, cause
		}
		if _, legacy := c.Get(legacyDownloadChallenge); legacy {
			return denyDownload(c), nil
		}
		result, err := ValidateSystemTokenOrJWT(c, r, nil)
		if err != nil {
			return nil, err
		}
		if !result.Valid {
			return denyDownload(c), nil
		}
		return nil, cause
	}
}

// Custom templates and source nodes can already contain links copied from
// the panel. Replace those credentials too, without editing the stored input.
func replaceEmbeddedTokens(response *httpx.Response, scoped string, others []string) {
	pairs := []string{scoped, scoped}
	for _, token := range others {
		if token != "" {
			pairs = append(pairs, weburl.Quote(token), scoped, url.QueryEscape(token), scoped, token, scoped)
		}
	}
	if len(pairs) == 2 {
		return
	}
	replacer := strings.NewReplacer(pairs...)
	body := string(response.Body())
	if replaced := replacer.Replace(body); replaced != body {
		response.SetBody([]byte(replaced))
	}
	if disposition := response.Header().Get("Content-Disposition"); disposition != "" {
		response.WithHeader("Content-Disposition", replacer.Replace(disposition))
	}
}
