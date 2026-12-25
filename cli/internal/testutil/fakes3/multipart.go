// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package fakes3

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// partPageSize is small, so that tests cover paged part lists.
const partPageSize = 2

type multipartUpload struct {
	bucket, key, contentType string
	parts                    map[int]object
}

// SetFault installs a hook that runs before each request. If it returns a
// non-empty S3 error code, the server rejects the request with that code.
func (s *Server) SetFault(fault func(*http.Request) string) {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	s.store.fault = fault
}

// MultipartUploads returns the number of multipart uploads that are neither
// completed nor aborted.
func (s *Server) MultipartUploads() int {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	return len(s.store.uploads)
}

// Object returns the bytes and content type of an object.
func (s *Server) Object(bucket, key string) (body []byte, contentType string, ok bool) {
	obj, ok := s.store.getObject(bucket, key)
	return obj.body, obj.contentType, ok
}

func (s *objectStore) handleMultipart(w http.ResponseWriter, r *http.Request, bucket, key string) {
	query := r.URL.Query()
	body, err := readPutBody(r)
	if err != nil {
		writeS3Error(w, http.StatusInternalServerError, "InternalError", "failed to read request body")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if r.Method == http.MethodPost && !query.Has("uploadId") {
		if s.buckets[bucket] == nil {
			writeS3Error(w, http.StatusNotFound, "NoSuchBucket", "bucket does not exist")
			return
		}
		id := fmt.Sprintf("upload-%d", time.Now().UnixNano())
		s.uploads[id] = &multipartUpload{bucket: bucket, key: key, contentType: r.Header.Get("Content-Type"), parts: map[int]object{}}
		writeXML(w, initiateMultipartUploadResult{Bucket: bucket, Key: key, UploadID: id})
		return
	}

	id := query.Get("uploadId")
	upload := s.uploads[id]
	if upload == nil || upload.bucket != bucket || upload.key != key {
		writeS3Error(w, http.StatusNotFound, "NoSuchUpload", "upload does not exist")
		return
	}
	switch r.Method {
	case http.MethodPut:
		number, err := strconv.Atoi(query.Get("partNumber"))
		if err != nil || number < 1 || number > 10_000 {
			writeS3Error(w, http.StatusBadRequest, "InvalidArgument", "invalid part number")
			return
		}
		sum := md5.Sum(body)
		upload.parts[number] = object{body: body, etag: hex.EncodeToString(sum[:])}
		w.Header().Set("ETag", `"`+upload.parts[number].etag+`"`)
	case http.MethodGet:
		s.writeParts(w, upload, query)
	case http.MethodDelete:
		delete(s.uploads, id)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPost:
		s.completeMultipart(w, id, upload, body)
	default:
		writeS3Error(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "method not allowed")
	}
}

func (s *objectStore) writeParts(w http.ResponseWriter, upload *multipartUpload, query url.Values) {
	marker, _ := strconv.Atoi(query.Get("part-number-marker"))
	result := listPartsResult{}
	for number, part := range upload.parts {
		if number > marker {
			result.Parts = append(result.Parts, partResult{PartNumber: number, ETag: `"` + part.etag + `"`, Size: len(part.body)})
		}
	}
	slices.SortFunc(result.Parts, func(a, b partResult) int { return a.PartNumber - b.PartNumber })
	if len(result.Parts) > partPageSize {
		result.Parts = result.Parts[:partPageSize]
		result.IsTruncated = true
		result.NextPartNumberMarker = result.Parts[partPageSize-1].PartNumber
	}
	writeXML(w, result)
}

func (s *objectStore) completeMultipart(w http.ResponseWriter, id string, upload *multipartUpload, body []byte) {
	var request completeMultipartUpload
	if err := xml.Unmarshal(body, &request); err != nil || len(request.Parts) == 0 {
		writeS3Error(w, http.StatusBadRequest, "MalformedXML", "invalid part list")
		return
	}
	var content []byte
	for _, listed := range request.Parts {
		part, ok := upload.parts[listed.PartNumber]
		if !ok || strings.Trim(listed.ETag, `"`) != part.etag {
			writeS3Error(w, http.StatusBadRequest, "InvalidPart", "part does not match")
			return
		}
		content = append(content, part.body...)
	}
	sum := md5.Sum(content)
	s.buckets[upload.bucket][upload.key] = object{body: content, contentType: upload.contentType, etag: hex.EncodeToString(sum[:]), modified: time.Now().UTC()}
	delete(s.uploads, id)
	writeXML(w, completeMultipartUploadResult{Bucket: upload.bucket, Key: upload.key})
}

func (s *objectStore) listMultipartUploads(w http.ResponseWriter, bucket string, query url.Values) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := listMultipartUploadsResult{}
	for id, upload := range s.uploads {
		if upload.bucket == bucket && strings.HasPrefix(upload.key, query.Get("prefix")) {
			result.Uploads = append(result.Uploads, uploadResult{Key: upload.key, UploadID: id})
		}
	}
	writeXML(w, result)
}

func writeXML(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(value)
}

type initiateMultipartUploadResult struct {
	XMLName  xml.Name `xml:"InitiateMultipartUploadResult"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	UploadID string   `xml:"UploadId"`
}

type listPartsResult struct {
	XMLName              xml.Name     `xml:"ListPartsResult"`
	IsTruncated          bool         `xml:"IsTruncated"`
	NextPartNumberMarker int          `xml:"NextPartNumberMarker,omitempty"`
	Parts                []partResult `xml:"Part"`
}

type partResult struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
	Size       int    `xml:"Size"`
}

type completeMultipartUpload struct {
	Parts []partResult `xml:"Part"`
}

type completeMultipartUploadResult struct {
	XMLName xml.Name `xml:"CompleteMultipartUploadResult"`
	Bucket  string   `xml:"Bucket"`
	Key     string   `xml:"Key"`
}

type listMultipartUploadsResult struct {
	XMLName     xml.Name       `xml:"ListMultipartUploadsResult"`
	IsTruncated bool           `xml:"IsTruncated"`
	Uploads     []uploadResult `xml:"Upload"`
}

type uploadResult struct {
	Key      string `xml:"Key"`
	UploadID string `xml:"UploadId"`
}
