package main

// Native app channel (csc-service) envelope keys: app-level constants
// extracted from libnacontroller.so strings (getKey1/getKey2 material).
// The product talks only to the native channel; the WeChat
// mini-program channel was removed (its OAuth cannot accept native
// login tokens, verified with a real account 2026-12-14).
const (
	nativeBaseURL    = "https://csc-service.sgcc.com.cn:28630"
	nativeSM2Public  = "04D54900D0B810444F98F4ECBA5DE20CACE10BF02635F3B4358EE24367519148B34CC4EB8421B220BA112BCA0CA6A43EAB10B96DD35A61E27921F09E81E622F10C"
	nativeSM2Private = "7915640AAC310B269B0EB6A6D1978113F41DD56E3F2C6368D4696E9C90BE82F4"
)
