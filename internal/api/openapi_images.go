package api

// oaImages adds the upload URLs (FR-151.16) to the OpenAPI document.
func oaImages(paths, schemas oaMap) {
	paths[UploadPath] = oaMap{
		"post": oaMap{"summary": "A one-time URL, for 10 minutes, to PUT a PNG, JPEG or WebP image into a page or an issue's description; the right to edit it is checked now and on the PUT. The answer holds a secret, so it is never kept and Idempotency-Key is ignored",
			"requestBody": oaBody(oaRef("ImageUploadIn")),
			"responses":   oaWith(oaMap{"201": oaAnswer("The upload URL and the markup of the image it will store", oaRef("ImageUpload"))}, oaErrors(oaWriteErrors...))},
		"put": oaMap{"summary": "Store the image of an upload URL: the body is the file's bytes, at most 5 MB and 4,096 by 4,096 pixels, converted as the web upload does. No bearer token: the URL's token authenticates it, once",
			"security":    []any{},
			"parameters":  []any{oaParam("token", "query", "The token of the upload URL", true)},
			"requestBody": oaMap{"required": true, "content": oaMap{"image/png": oaMap{}, "image/jpeg": oaMap{}, "image/webp": oaMap{}, "application/octet-stream": oaMap{}}},
			"responses": oaWith(oaMap{
				"201": oaAnswer("The stored image", oaRef("UploadedImage")),
				"403": oaAnswer("forbidden: the URL's person was deactivated, or lost the right to edit the target", oaRef("ErrorBody")),
				"404": oaAnswer("not_found: an unknown token", oaRef("ErrorBody")),
				"410": oaAnswer("refused: the URL expired or was used", oaRef("ErrorBody")),
				"413": oaAnswer("refused: a file over 5 MB", oaRef("ErrorBody")),
				"422": oaAnswer("refused: a file that is not a PNG, JPEG or WebP image within the limits", oaRef("ErrorBody")),
				"503": oaAnswer("internal: another image is being converted, with Retry-After", oaRef("ErrorBody")),
			}, oaErrors("429"))},
	}
	schemas["ImageUploadIn"] = oaObj([]string{"name"}, oaMap{"page": oaStr("A page's id; or issue"), "issue": oaStr("An issue's key; or page"),
		"name": oaStr("The file's name or path on the client, for the curl line"), "alt": oaStr("The image's alt text; the name without its extension by default")})
	schemas["ImageUpload"] = oaObj([]string{"url", "method", "expires", "curl", "id", "markup"}, oaMap{"url": oaStr("The one-time upload URL"), "method": oaStr("PUT"),
		"expires": oaStr("When the URL stops working, RFC 3339"), "curl": oaStr("A curl line that uploads the named file"),
		"id": oaStr("The id the image will have"), "markup": oaStr("The line that embeds it: ![alt](lib:<id>)")})
	schemas["UploadedImage"] = oaObj([]string{"id", "width", "height", "markup"}, oaMap{"id": oaStr("The image's id"),
		"width": oaMap{"type": "integer"}, "height": oaMap{"type": "integer"}, "markup": oaStr("The line that embeds it: ![alt](lib:<id>)")})
}
