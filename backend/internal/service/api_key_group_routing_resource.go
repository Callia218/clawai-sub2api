package service

import "strings"

// primaryBoundResourceCreate reports a model-bearing POST that creates an
// upstream resource whose later reads carry no model: the client polls by task,
// video, cache or call ID. Those follow-up requests cannot be routed by model,
// so they resolve to the key's default group. Allowing such a create on a
// secondary group would make already-billed work unpollable and, when the two
// groups use different platforms, unroutable. Reject it before any upstream
// side effect instead of silently spending in the default group.
//
// Reads (method GET) never reach this check: the middleware only classifies
// model-bearing requests here.
func primaryBoundResourceCreate(path string) bool {
	switch path {
	case "/live", "/realtime/calls":
		// OpenAI Live: the sideband and call lookup use the call id only.
		return true
	case "/videos", "/videos/generations", "/videos/edits", "/videos/extensions":
		// Grok video tasks are polled without a model.
		return true
	case "/cachedContents":
		// Gemini explicit cache ids are read and deleted without a model.
		return true
	}
	// Seedance task ids, including the legacy root aliases.
	return strings.HasSuffix(path, "/contents/generations/tasks")
}
