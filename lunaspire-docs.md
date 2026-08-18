# Documentation

## DEV

### **Only works if APP_ENV == "development"**

### POST: /dev/sign-jwt
Signs JWT

## CDN

### GET /cdn/download

Accepts:
`query?token={DownloadJWT}`

`DownloadJWT` token:
```json
{
    "type": "cdn-download",
    "file_id": uint	
}
```

Sends file in response.

### GET /cdn/info

Accepts:
`query?token={GetInfoJWT}`

`GetInfoJWT` token:

```json
{
    "type": "cdn-info",
    "search_field": string,
    "search_values": []string,
    "send": {fields}
}

```

Search fields:

`id filehash object_id user_id original_name mimetype`

Send fields:<br>*Should be separated with `";"`:*

`id downloads object_id user_id mimetype size original_name visibility created_at deleted_at delete_reason path`

#### Example:

Token body:

```json
{
    "type": "cdn-info",
    "search_field": "object_id",
    "search_values": ["12"],
    "send": "id;object_id;mimetype;path"
}

```

Response:

```json
{
    "info": [
        {
            "id": 3,
            "object_id": "12",
            "mimetype": "image/png",
            "path": "/public/aa/bb/aabb...zz.png"
        }
    ],
    "message": "ok",
    "status": 200
}

```

---

#### Security Behavior Notes:

* `id` is **always** included in the response objects, even if omitted in the `send` parameter.
* If `visibility` is `"private"` or the file has been soft-deleted (`deleted_at` is valid), the `path` field is automatically hidden from the output.
* The `deleted_at` and `delete_reason` fields are strictly wiped from the response if the file is active (not deleted).

### DELETE: /cdn/delete

Accepts:
`query?token={DeleteJWT}`

`DeleteJWT` token:
```json
{
    "type": "cdn-delete",
    "file_ids": []uint,
	"reason": "Any reason here, 'DMCA' for example"
}
```

#### Example:
Token body:
```json
{
    "type": "cdn-delete",
    "file_ids": [1,2,3,4,5,6,7],
    "reason": "Debug" 
}
```

Response:
```json
{
    "deleted": [
        3,
        4,
        5,
        6,
        7
    ],
    "failed": null,
    "message": "Batch deletion completed",
    "status": 200
}
```

### POST: /cdn/upload

Accepts: `FormData`

| Field    | Data     |
| -------- | -------- |
| file     | One file |
| token    | `{UploadJWT}`|

`UploadJWT` token:
```json
{
    "type": "cdn-upload",
    "object": string,
	"user": string,
    "guard": string,
    "mode": "public" || "private",
    
    // optional:
    "accept": "mimetypes",
    "img_opts": {
        "mw": uint, // Max width
        "mh": uint, // Max height
        "jq": uint, // JPEG Quality, if present - converts image to jpeg
    }
}
```

To confirm the upload server returns `UploadConfirmJWT` token:
```json
{
    "type": "cdn-confirm",
    "guard": from {UploadJWT},
    "file_id": uint
}
```

#### Example:
Token body:
```json
{
    "type": "cdn-upload",
    "user": "1",
    "object": "12",
    "guard": "abcdefg",
    "mode": "public",
    "accept": "image/*;!image/svg+xml"
}
```

Response:
```json
{
    "confirm_token": {UploadConfirmJWT},
    "decoded": {
        "type": "cdn-confirm",
        "guard": "abcdefg",
        "file_id": 9
    },
    "filepath": "public/aa/bb/aabb...yyzz.png" // filepath if public
}
```

## IMAGES

### GET /img/{hash}@{width}x{height}.{ext}

Dynamic image resizing endpoint with disk caching for public files.

Parameters:
- `hash`: SHA-256 hash of the public image file.
- `width`: Desired width in pixels (0..4096). Set `0` for proportional auto-scaling based on `height`.
- `height`: Desired height in pixels (0..4096). Set `0` for proportional auto-scaling based on `width`.
- `ext`: File format extension (e.g. `jpg`, `png`).

Notes:
- At least one dimension (`width` or `height`) must be greater than `0`.
- Only accessible for public, active files (`visibility = "public"`). Private files return `404 Not Found`.
- Resized images are cached on disk at `public/cache/{shard1}/{shard2}/{hash}_{width}x{height}.{ext}`.

Example:
`GET /img/a1b2c3d4e5f6...7890@300x0.jpg`

## Notifications

### PUT: /notifications/send
Accepts:
`query?token={SendJWT}`

`SendJWT` token:
```json
{
    "type": "notify-send",
    "title": string,
	"content": string,
    "user": int,
    "meta": { 
        // example:
        "icon": "settings", 
        "level": "red" 
        // Or any json here 
    }
}
```

Example response: 
```json
{
    "id": 44,
    "status": "ok"
}
```

### GET: /notifications/list
Accepts:
`query?token={GetJWT}&page={int}&limit={int}`

`GetJWT` token:
```json
{
    "type": "notify-get",
    "user": int
}
```

Example response:
```json
{
    "data": [
        {
            "ID": 44,
            "Title": "Hello, world!",
            "Content": "Programmed to work and not to feel",
            "Meta": {
                "icon": "settings"
            },
            "UserId": 12,
            "ViewedAt": 1776104930,
            "CreatedAt": 1776104900,
            "UpdatedAt": 1776104930
        }
    ],
    "status": "ok",
    "total": 31,
    "total_unread": 0
}
```

### GET: /notifications/stream

Long-poll endpoint

Accepts:
`query?token={GetJWT}&wait={int}s`

`GetJWT` token:
```json
{
    "type": "notify-get",
    "user": int
}
```
Response if no notifications in time: 204 No Content

Example response if got notification:
```json
{
    "payload": {
        "ID": 45,
        "Title": "Hello, world!",
        "Content": "Programmed to work and not to feel",
        "Meta": {
            "icon": "settings"
        },
        "UserId": 12,
        "ViewedAt": 1776104930,
        "CreatedAt": 1776104900,
        "UpdatedAt": 1776104930
    },
    "status": "ok"
}
```