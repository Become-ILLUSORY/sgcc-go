package main

// Mini-program application constants extracted from platConfig in the
// official WeChat mini program package (app-level constants, not user data).
const (
	appClientID      = "d7049ccdd2414afcbb64a2ac7304053e"
	appClientSecret  = "ab8142cada6f4dfcb787f747873634ce"
	appSM2PublicKey  = "046EF84853C0E815C2EBCE0EAABD98E25BD1997C5C66CF555A73FE9D6551D1A628E72232CE248FBED1884A2263608E83A291E8179AE17CDBD5F378730B9004AB21"
	appAccountType   = "02"
	appChannelCode   = "3369"
	appRedirectURL   = "/OPF_TRQG5UQN/OPF_M0K4URCA/index.html" // hardcoded in ph_getAccessToken/toGrantAuthorization; platConfig.redirect_url differs and is not used for authorize
	captchaSliderAID = "194612183"
	captchaImageAID  = "190900660"
	appID            = "wx5899bdb8721621d6"
	apiBaseURL       = "https://csc-open.sgcc.com.cn:28086"
)
