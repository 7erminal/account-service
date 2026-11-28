package controllers

func outcome(code string) string {
	if code == "200" || code == "201" {
		return "success"
	}
	return "error"
}
