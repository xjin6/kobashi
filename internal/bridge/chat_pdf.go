package bridge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/xjin6/kobashi/internal/pdfinput"
)

// Each adapter shares one budget across all PDF parts in the incoming turn.
// The final adapter also counts ordinary images against the model's limit.
type chatPDFBudget struct {
	pages, inputBytes, outputBytes int
}

var renderChatPDF = (pdfinput.Renderer{}).Render

func expandChatPDF(ctx context.Context, dataURL string, model object, files *chatPDFBudget) ([]any, error) {
	const prefix = "data:application/pdf;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		return nil, errors.New("PDF attachments must contain inline PDF bytes")
	}
	if nested(model, "capabilities", "supports", "vision") != true {
		return nil, errors.New("this Chat model cannot read PDF pages because it does not support vision")
	}
	encoded := dataURL[len(prefix):]
	limit := min(pdfinput.MaxFileBytes, (24<<20)-files.inputBytes)
	if limit <= 0 || len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return nil, errors.New("inline PDF exceeds the 16 MiB file or 24 MiB request limit")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > limit {
		return nil, errors.New("invalid or oversized inline PDF data")
	}
	pageLimit := pdfinput.MaxPages
	vision := obj(nested(model, "capabilities", "limits", "vision"))
	if n := number(vision["max_prompt_images"]); n > 0 && n < float64(pageLimit) {
		pageLimit = int(n)
	}
	pageLimit -= files.pages
	sizeLimit := pdfinput.MaxPageBytes
	if n := number(vision["max_prompt_image_size"]); n > 0 && n < float64(sizeLimit) {
		sizeLimit = int(n)
	}
	remaining := pdfinput.MaxTotalBytes - files.outputBytes
	if pageLimit <= 0 || remaining <= 0 {
		return nil, errors.New("PDF page or image budget exhausted; attach a smaller page range")
	}
	mime := "image/jpeg"
	if formats := stringsOf(vision["supported_media_types"]); len(formats) > 0 && !contains(formats, mime) {
		if !contains(formats, "image/png") {
			return nil, errors.New("this model accepts neither JPEG nor PNG PDF pages")
		}
		mime = "image/png"
	}
	pages, err := renderChatPDF(ctx, data, pdfinput.Limits{MaxPages: pageLimit, MaxPageBytes: sizeLimit, MaxTotalBytes: remaining, MIME: mime})
	if err != nil {
		return nil, fmt.Errorf("could not read PDF attachment: %w", err)
	}
	out := make([]any, 0, len(pages))
	for _, page := range pages {
		out = append(out, object{"type": "image_url", "image_url": object{"url": "data:" + page.MIME + ";base64," + base64.StdEncoding.EncodeToString(page.Data)}})
		files.outputBytes += len(page.Data)
	}
	files.pages += len(pages)
	files.inputBytes += len(data)
	return out, nil
}

func labeledChatPDFPages(ctx context.Context, dataURL, name string, model object, budget *chatPDFBudget) ([]any, error) {
	pages, err := expandChatPDF(ctx, dataURL, model, budget)
	if err != nil || name == "" {
		return pages, err
	}
	return append([]any{object{"type": "text", "text": "PDF attachment: " + name}}, pages...), nil
}

func chatImageCount(parts []any) int {
	n := 0
	for _, part := range parts {
		if obj(part)["type"] == "image_url" {
			n++
		}
	}
	return n
}

func inlineChatPDF(part object) (dataURL, name string, pdf bool) {
	switch part["type"] {
	case "file":
		file := obj(part["file"])
		dataURL, name = str(file["file_data"]), str(file["filename"])
		if strings.HasPrefix(dataURL, "data:application/pdf;base64,") {
			return dataURL, name, true
		}
		if strings.HasSuffix(strings.ToLower(name), ".pdf") {
			if dataURL != "" && !strings.Contains(dataURL, ":") {
				dataURL = "data:application/pdf;base64," + dataURL
			}
			return dataURL, name, true
		}
	case "image_url":
		dataURL = str(nested(part, "image_url", "url"))
		if strings.HasPrefix(dataURL, "data:application/pdf;base64,") {
			return dataURL, "", true
		}
	}
	return "", "", false
}

// Both Grok and Antigravity can send native Chat content. Keep parallel tool
// replies adjacent and attach their pages only after the tool batch.
func convertInlineChatPDFs(ctx context.Context, body, model object) (bool, error) {
	messages := arr(body["messages"])
	var budget chatPDFBudget
	var transformed, attachments []any
	images := 0
	changed := false
	for i, value := range messages {
		message := obj(value)
		tool := message["role"] == "tool"
		var content []any
		converted := false
		parts := arr(message["content"])
		for j, part := range parts {
			url, filename, pdf := inlineChatPDF(obj(part))
			if !pdf {
				if converted {
					content = append(content, part)
				}
				if obj(part)["type"] == "image_url" {
					images++
				}
				continue
			}
			if !strings.HasPrefix(url, "data:application/pdf;base64,") {
				return false, errors.New("the client must supply the PDF as inline data; file IDs and URLs cannot be opened through this Chat model")
			}
			if !tool && message["role"] != "user" {
				return false, errors.New("PDF attachments must come from the user or a tool result")
			}
			pages, err := labeledChatPDFPages(ctx, url, filename, model, &budget)
			if err != nil {
				return false, err
			}
			if !converted {
				content = append(content, parts[:j]...)
				converted = true
			}
			images += chatImageCount(pages)
			if tool {
				attachments = append(attachments, object{"type": "text", "text": "Attachment from tool call " + str(message["tool_call_id"]) + ":"})
				attachments = append(attachments, pages...)
			} else {
				content = append(content, pages...)
			}
		}
		if converted {
			message["content"] = content
			if tool && len(content) == 0 {
				message["content"] = ""
			}
			if !changed {
				transformed = append(transformed, messages[:i]...)
				changed = true
			}
		}
		if changed {
			transformed = append(transformed, value)
		}
		if len(attachments) != 0 && (i+1 == len(messages) || obj(messages[i+1])["role"] != "tool") {
			transformed = append(transformed, object{"role": "user", "content": attachments})
			attachments = nil
		}
	}
	if changed {
		if limit := int(number(nested(model, "capabilities", "limits", "vision", "max_prompt_images"))); limit > 0 && images > limit {
			return false, errors.New("PDF pages and images exceed this model's input image limit")
		}
		body["messages"] = transformed
	}
	return changed, nil
}
