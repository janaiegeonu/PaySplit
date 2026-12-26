package main

import (
	"errors"
	"strings"
)

func financialConfigEnabled(raw string, kyc bool) (bool, error) {
	switch raw {
	case "", "0":
		return false, nil
	case "1":
		if kyc {
			return true, nil
		}
	}
	return false, errors.New("ENABLE_HOSTED_FINANCIAL_CONFIG requires 0 or 1 and enabled sandbox KYC")
}
func financialConfigRoute(method, path string) bool {
	switch path {
	case "/api/salary-account", "/api/beneficiaries/banks":
		return method == "GET"
	case "/api/salary-account/provision", "/api/beneficiaries/resolve":
		return method == "POST"
	case "/api/beneficiaries", "/api/split-rules":
		return method == "GET" || method == "POST"
	}
	for _, base := range []string{"/api/wallets/", "/api/beneficiaries/", "/api/split-rules/"} {
		if !strings.HasPrefix(path, base) {
			continue
		}
		p := strings.Split(strings.TrimPrefix(path, base), "/")
		if !recordID.MatchString(p[0]) {
			return false
		}
		if len(p) == 1 {
			return base != "/api/wallets/" && (method == "GET" || method == "PUT")
		}
		if len(p) != 2 {
			return false
		}
		if base == "/api/split-rules/" {
			return (p[1] == "history" && method == "GET") || ((p[1] == "activate" || p[1] == "pause" || p[1] == "delete") && method == "POST")
		}
		return (p[1] == "archive" && method == "POST") || (base == "/api/beneficiaries/" && p[1] == "activity" && method == "GET")
	}
	return false
}
