package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/jwt"
	"lunaspire/src/common/metrics"
	"lunaspire/src/common/rdb"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
)

const maxNotificationTitleRunes = 255

func AcceptNotificationHandler(w http.ResponseWriter, r *http.Request) {
	tokenString := jwt.ExtractToken(r)
	if tokenString == "" {
		response.Error(w, http.StatusUnauthorized, "token is required")
		return
	}

	claims, err := CheckSendToken(tokenString)
	if err != nil {
		msg := "Unauthorized"
		if env.IsDev() {
			msg = "Unauthorized: " + err.Error()
		}
		response.Error(w, http.StatusUnauthorized, msg)
		return
	}

	if utf8.RuneCountInString(claims.Title) > maxNotificationTitleRunes {
		response.Error(w, http.StatusBadRequest, "Notification title exceeds maximum length of 255 characters")
		return
	}

	notif := &db.Notification{
		Title:   claims.Title,
		Content: claims.Content,
		UserId:  claims.UserID,
		Meta:    claims.Meta,
	}

	createdNotif, err := db.CreateNotification(notif)
	if err != nil {
		log.Printf("Failed to create notification: %v", err)
		response.Error(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status": "ok",
		"id":     createdNotif.ID,
	})
}

func LongPollingHandler(w http.ResponseWriter, r *http.Request) {
	tokenString := jwt.ExtractToken(r)
	if tokenString == "" {
		response.Error(w, http.StatusUnauthorized, "token is required")
		return
	}

	claims, err := CheckGetToken(tokenString)
	if err != nil {
		msg := "Unauthorized"
		if env.IsDev() {
			msg = "Unauthorized: " + err.Error()
		}
		response.Error(w, http.StatusUnauthorized, msg)
		return
	}

	userIDStr := strconv.FormatInt(claims.UserID, 10)

	waitTime := r.URL.Query().Get("wait")
	if waitTime == "" {
		waitTime = "30s"
	}
	wt, err := time.ParseDuration(waitTime)
	if err != nil || wt < rdb.MinWaitDuration || wt > rdb.MaxWaitDuration {
		response.Error(w, http.StatusBadRequest, "Invalid wait time (allowed: 1s to 60s)")
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(wt + 10*time.Second))

	metrics.AddActiveStreams(1)
	defer metrics.AddActiveStreams(-1)

	payloadRaw, err := rdb.FetchNotification(r.Context(), userIDStr, wt)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		log.Printf("Redis error for user %s: %v", userIDStr, err)
		response.Error(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if payloadRaw == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	var notification db.Notification

	err = json.Unmarshal([]byte(payloadRaw), &notification)
	if err != nil {
		log.Printf("Unmarshal error for user %s: %v", userIDStr, err)
		response.Error(w, http.StatusInternalServerError, "Data corruption error")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"payload": notification,
	})
}

func ListNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := inboxUser(w, r)
	if !ok {
		return
	}

	page := r.URL.Query().Get("page")
	if page == "" {
		page = "1"
	}
	pageInt, err := strconv.Atoi(page)
	if err != nil || pageInt <= 0 {
		response.Error(w, http.StatusBadRequest, "Invalid page value")
		return
	}

	limit := r.URL.Query().Get("limit")
	if limit == "" {
		limit = "20"
	}
	limitInt, err := strconv.Atoi(limit)
	if err != nil || limitInt <= 0 || limitInt > 100 {
		response.Error(w, http.StatusBadRequest, "Invalid limit value")
		return
	}

	total_notifies, total_unreads, err := db.GetTotalNotifications(userID)
	if err != nil {
		log.Printf("Database error for user %d: %v", userID, err)
		response.Error(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	notifies, err := db.GetUserNotifications(userID, pageInt, limitInt)
	if err != nil {
		log.Printf("Database error for user %d: %v", userID, err)
		response.Error(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status":       "ok",
		"total":        total_notifies,
		"total_unread": total_unreads,
		"data":         notifies,
	})
}

func ReadMarkHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := inboxUser(w, r)
	if !ok {
		return
	}

	if err := db.MarkAllAsViewed(userID); err != nil {
		log.Printf("Database error marking notifications read: %v", err)
		response.Error(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status": "ok",
	})
}

var Routes = []types.RouteOptions{
	{
		Method:  "PUT",
		Path:    "/notifications/send",
		Handler: AcceptNotificationHandler,
	},
	{
		Method:  "GET",
		Path:    "/notifications/stream",
		Handler: LongPollingHandler,
	},
	{
		Method:    "GET",
		Path:      "/notifications/list",
		Handler:   ListNotificationsHandler,
		RateLimit: inboxRateLimit,
	},
	{
		Method:    "POST",
		Path:      "/notifications/read-mark",
		Handler:   ReadMarkHandler,
		RateLimit: inboxRateLimit,
	},
}
