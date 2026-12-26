package response

import (
	"encoding/json"
	"net/http"

	"lunaspire/src/common/env"
)

type Header map[string]string

func JSON(w http.ResponseWriter, status int, data interface{}, extraHeaders ...Header) {
	w.Header().Set("Content-Type", "application/json")

	for _, h := range extraHeaders {
		for key, value := range h {
			w.Header().Set(key, value)
		}
	}

	jsonData, err := json.Marshal(data)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(status)
	w.Write(jsonData)
}

func Error(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, map[string]interface{}{
		"message": msg,
		"status":  status,
	})
}

func DevError(w http.ResponseWriter, status int, prodMsg string, err error) {
	msg := prodMsg
	if env.IsDev() && err != nil {
		msg = err.Error()
	}
	Error(w, status, msg)
}
