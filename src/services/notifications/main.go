package notifications

import (
	"encoding/json"
	"log"
	"lunaspire/src/common/db"
	"lunaspire/src/common/rdb"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
	"net/http"
	"strconv"
	"time"
)

func AcceptNotificationHandler(w http.ResponseWriter, r *http.Request) {
	tokenString := r.URL.Query().Get("token")
	if tokenString == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "token is required",
			"status":  http.StatusUnauthorized,
		})
		return
	}

	claims, err := CheckSendToken(tokenString)
	if err != nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "Unauthorized: " + err.Error(),
			"status":  http.StatusUnauthorized,
		})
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
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Internal Server Error",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status": "ok",
		"id":     createdNotif.ID,
	})
}

func LongPollingHandler(w http.ResponseWriter, r *http.Request) {
	tokenString := r.URL.Query().Get("token")
	if tokenString == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "token is required",
			"status":  http.StatusUnauthorized,
		})
		return
	}

	claims, err := CheckGetToken(tokenString)

	if err != nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "Unauthorized: " + err.Error(),
			"status":  http.StatusUnauthorized,
		})
		return
	}

	userIDStr := strconv.FormatInt(claims.UserID, 10)

	waitTime := r.URL.Query().Get("wait")
	if waitTime == "" {
		waitTime = "30s"
	}
	wt, err := time.ParseDuration(waitTime)

	if err != nil {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Invalid wait time",
			"status":  http.StatusBadRequest,
		})
		return
	}

	payloadRaw, err := rdb.FetchNotification(userIDStr, wt)

	if err != nil {
		log.Printf("Redis error for user %s: %v", userIDStr, err)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Internal Server Error",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	if payloadRaw == "" {
		response.JSON(w, http.StatusNoContent, map[string]interface{}{
			"message": "No new notifications",
			"status":  http.StatusNoContent,
		})
		return
	}

	var notification db.Notification

	err = json.Unmarshal([]byte(payloadRaw), &notification)
	if err != nil {
		log.Printf("Unmarshal error for user %s: %v", userIDStr, err)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Data corruption error",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"status":  "ok",
		"payload": notification,
	})
}

func ListNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	tokenString := r.URL.Query().Get("token")
	if tokenString == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "token is required",
			"status":  http.StatusUnauthorized,
		})
		return
	}

	claims, err := CheckGetToken(tokenString)
	if err != nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "Unauthorized: " + err.Error(),
			"status":  http.StatusUnauthorized,
		})
		return
	}

	page := r.URL.Query().Get("page")
	if page == "" {
		page = "1"
	}
	pageInt, err := strconv.Atoi(page)
	if err != nil || pageInt <= 0 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Invalid page value",
			"status":  http.StatusBadRequest,
		})
		return
	}

	limit := r.URL.Query().Get("limit")
	if limit == "" {
		limit = "20"
	}
	limitInt, err := strconv.Atoi(limit)
	if err != nil || limitInt <= 0 || limitInt > 100 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Invalid limit value",
			"status":  http.StatusBadRequest,
		})
		return
	}

	total_notifies, total_unreads, err := db.GetTotalNotifications(claims.UserID)

	if err != nil {
		log.Printf("Database error for user %d: %v", claims.UserID, err)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Internal Server Error",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	notifies, err := db.GetUserNotifications(claims.UserID, pageInt, limitInt)
	if err != nil {
		log.Printf("Database error for user %d: %v", claims.UserID, err)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Internal Server Error",
			"status":  http.StatusInternalServerError,
		})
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
	tokenString := r.URL.Query().Get("token")
	if tokenString == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "token is required",
			"status":  http.StatusUnauthorized,
		})
		return
	}

	claims, err := CheckGetToken(tokenString)
	if err != nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "Unauthorized: " + err.Error(),
			"status":  http.StatusUnauthorized,
		})
		return
	}

	if err := db.MarkAllAsViewed(claims.UserID); err != nil {
		log.Printf("Database error marking notifications read: %v", err)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Internal Server Error",
			"status":  http.StatusInternalServerError,
		})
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
		Method:  "GET",
		Path:    "/notifications/list",
		Handler: ListNotificationsHandler,
	},
	{
		Method:  "POST",
		Path:    "/notifications/read-mark",
		Handler: ReadMarkHandler,
	},
}
