package testworld

// S3 modeling for the mock (service-wave slice 2). S3 is restXml with HTTP
// path/verb/query routing, not X-Amz-Target JSON, so it is intercepted early in
// ServeHTTP (like Lambda) before the generic body-consuming dispatch. The app
// builds its S3 client with UsePathStyle, so requests are path-style:
//
//   GET    /{bucket}?list-type=2&prefix=&delimiter=/   ListObjectsV2
//   HEAD   /{bucket}/{key}                              HeadObject
//   GET    /{bucket}/{key}                              GetObject
//   PUT    /{bucket}/{key}                              PutObject
//   POST   /{bucket}/{key}?uploads                      CreateMultipartUpload
//   PUT    /{bucket}/{key}?partNumber=&uploadId=        UploadPart
//   POST   /{bucket}/{key}?uploadId=                    CompleteMultipartUpload
//   DELETE /{bucket}/{key}?uploadId=                    AbortMultipartUpload
//   POST   /{bucket}?delete                             DeleteObjects
//
// Response shapes derive from the generated aws-sdk-go-v2/service/s3 types; the
// real *s3.Client round-trips in mock_s3_test.go are the smithy-fidelity gate.
// Because S3 XML element names are not exposed as struct tags we can read back,
// we build the XML explicitly but key every element off the modeled wire grammar
// and prove fidelity by deserializing through the generated client.

import (
	"encoding/xml"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// routeS3 reports whether a request is an S3 request (SigV4 signing name "s3")
// and returns the bucket + key parsed from the path-style URL.
func routeS3(r *http.Request) (bucket, key string, ok bool) {
	signingName, _ := parseCredentialScope(r.Header.Get("Authorization"))
	if signingName != "s3" {
		return "", "", false
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		return "", "", false
	}
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return p[:i], p[i+1:], true
	}
	return p, "", true
}

// serveS3 dispatches one S3 request against the world. It returns the recorded
// (operation, status, errText) for the call log.
func (s *MockServer) serveS3(w http.ResponseWriter, world World, region string, r *http.Request, bucket, key string, body []byte) (operation string, status int, errText string) {
	q := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && q.Get("list-type") == "2":
		return s.s3ListObjectsV2(w, world, region, bucket, q)
	case r.Method == http.MethodHead && key != "":
		return s.s3HeadObject(w, world, region, bucket, key)
	case r.Method == http.MethodGet && key != "":
		return s.s3GetObject(w, world, region, bucket, key)
	case r.Method == http.MethodPost && q.Has("delete"):
		return s.s3DeleteObjects(w, world, region, bucket, body)
	case r.Method == http.MethodPost && q.Has("uploads") && key != "":
		return s.s3CreateMultipartUpload(w, bucket, key)
	case r.Method == http.MethodPut && q.Get("uploadId") != "" && key != "":
		return s.s3UploadPart(w, q)
	case r.Method == http.MethodPost && q.Get("uploadId") != "" && key != "":
		return s.s3CompleteMultipartUpload(w, bucket, key)
	case r.Method == http.MethodDelete && q.Get("uploadId") != "" && key != "":
		return s.s3AbortMultipartUpload(w)
	case r.Method == http.MethodPut && key != "":
		return s.s3PutObject(w, bucket, key)
	}
	writeS3ErrorXML(w, http.StatusBadRequest, "NotImplemented", "S3 operation is not modeled by this harness")
	return "Unknown", http.StatusBadRequest, "unmodeled S3 operation"
}

// bucketFixture finds the bucket by name and region.
func (s *MockServer) bucketFixture(world World, region, bucket string) *S3BucketFixture {
	for i := range world.S3Buckets {
		b := &world.S3Buckets[i]
		if b.Region != "" && b.Region != region {
			continue
		}
		if b.Name == bucket {
			return b
		}
	}
	return nil
}

// --- ListObjectsV2 ---

func (s *MockServer) s3ListObjectsV2(w http.ResponseWriter, world World, region, bucket string, q map[string][]string) (string, int, string) {
	if errFixture, ok := s.mockError("s3", "ListObjectsV2", scopeID(region), region, ""); ok {
		writeS3ErrorXML(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return "ListObjectsV2", errFixture.Status, ""
	}
	b := s.bucketFixture(world, region, bucket)
	if b == nil {
		writeS3ErrorXML(w, http.StatusNotFound, "NoSuchBucket", "bucket not found: "+bucket)
		return "ListObjectsV2", http.StatusNotFound, "no such bucket"
	}
	prefix := first(q, "prefix")
	delim := first(q, "delimiter")

	type objOut struct {
		key, sc string
		size    int
	}
	var objects []objOut
	prefixes := map[string]bool{}
	for _, obj := range b.Objects {
		if !strings.HasPrefix(obj.Key, prefix) {
			continue
		}
		rest := obj.Key[len(prefix):]
		if delim != "" {
			if i := strings.Index(rest, delim); i >= 0 {
				prefixes[prefix+rest[:i+len(delim)]] = true
				continue
			}
		}
		sc := obj.StorageClass
		if sc == "" {
			sc = "STANDARD"
		}
		objects = append(objects, objOut{key: obj.Key, sc: sc, size: len(obj.Body)})
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].key < objects[j].key })
	cps := make([]string, 0, len(prefixes))
	for p := range prefixes {
		cps = append(cps, p)
	}
	sort.Strings(cps)

	var b2 strings.Builder
	b2.WriteString(xml.Header)
	b2.WriteString(`<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	b2.WriteString("<Name>" + xmlEsc(bucket) + "</Name>")
	b2.WriteString("<Prefix>" + xmlEsc(prefix) + "</Prefix>")
	b2.WriteString("<KeyCount>" + strconv.Itoa(len(objects)) + "</KeyCount>")
	b2.WriteString("<MaxKeys>1000</MaxKeys>")
	b2.WriteString("<IsTruncated>false</IsTruncated>")
	if delim != "" {
		b2.WriteString("<Delimiter>" + xmlEsc(delim) + "</Delimiter>")
	}
	stamp := time.Unix(0, 0).UTC().Format("2006-01-02T15:04:05.000Z")
	for _, o := range objects {
		b2.WriteString("<Contents>")
		b2.WriteString("<Key>" + xmlEsc(o.key) + "</Key>")
		b2.WriteString("<LastModified>" + stamp + "</LastModified>")
		b2.WriteString("<ETag>&quot;etag-" + xmlEsc(o.key) + "&quot;</ETag>")
		b2.WriteString("<Size>" + strconv.Itoa(o.size) + "</Size>")
		b2.WriteString("<StorageClass>" + xmlEsc(o.sc) + "</StorageClass>")
		b2.WriteString("</Contents>")
	}
	for _, p := range cps {
		b2.WriteString("<CommonPrefixes><Prefix>" + xmlEsc(p) + "</Prefix></CommonPrefixes>")
	}
	b2.WriteString("</ListBucketResult>")
	writeXML(w, b2.String())
	return "ListObjectsV2", http.StatusOK, ""
}

// --- HeadObject / GetObject ---

func (s *MockServer) s3HeadObject(w http.ResponseWriter, world World, region, bucket, key string) (string, int, string) {
	obj := s.objectFixture(world, region, bucket, key)
	if obj == nil {
		w.WriteHeader(http.StatusNotFound)
		return "HeadObject", http.StatusNotFound, "no such key"
	}
	setObjectHeaders(w, obj)
	w.Header().Set("x-amz-meta-author", "testworld")
	w.WriteHeader(http.StatusOK)
	return "HeadObject", http.StatusOK, ""
}

func (s *MockServer) s3GetObject(w http.ResponseWriter, world World, region, bucket, key string) (string, int, string) {
	obj := s.objectFixture(world, region, bucket, key)
	if obj == nil {
		writeS3ErrorXML(w, http.StatusNotFound, "NoSuchKey", "no such key: "+key)
		return "GetObject", http.StatusNotFound, "no such key"
	}
	setObjectHeaders(w, obj)
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, obj.Body)
	return "GetObject", http.StatusOK, ""
}

func setObjectHeaders(w http.ResponseWriter, obj *S3ObjectFixture) {
	ct := obj.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	sc := obj.StorageClass
	if sc != "" && sc != "STANDARD" {
		w.Header().Set("x-amz-storage-class", sc)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(obj.Body)))
	w.Header().Set("ETag", `"etag-`+obj.Key+`"`)
	w.Header().Set("Last-Modified", time.Unix(0, 0).UTC().Format(http.TimeFormat))
}

func (s *MockServer) objectFixture(world World, region, bucket, key string) *S3ObjectFixture {
	b := s.bucketFixture(world, region, bucket)
	if b == nil {
		return nil
	}
	for i := range b.Objects {
		if b.Objects[i].Key == key {
			return &b.Objects[i]
		}
	}
	return nil
}

// --- PutObject ---

func (s *MockServer) s3PutObject(w http.ResponseWriter, bucket, key string) (string, int, string) {
	// The mock does not persist puts into the read-only world snapshot; it
	// acknowledges the write so the client deserializes a success. The svc/s3
	// integration test asserts the put round-trips via the call log + a real
	// client response, not via a subsequent list.
	w.Header().Set("ETag", `"etag-`+key+`"`)
	w.WriteHeader(http.StatusOK)
	return "PutObject", http.StatusOK, ""
}

// --- DeleteObjects ---

func (s *MockServer) s3DeleteObjects(w http.ResponseWriter, _ World, _, bucket string, body []byte) (string, int, string) {
	// Parse the Delete request to echo the deleted keys (Quiet mode still
	// validates the request body shape through the generated serializer).
	var req struct {
		XMLName xml.Name `xml:"Delete"`
		Objects []struct {
			Key string `xml:"Key"`
		} `xml:"Object"`
		Quiet bool `xml:"Quiet"`
	}
	_ = xml.Unmarshal(body, &req)
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<DeleteResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	if !req.Quiet {
		for _, o := range req.Objects {
			b.WriteString("<Deleted><Key>" + xmlEsc(o.Key) + "</Key></Deleted>")
		}
	}
	b.WriteString("</DeleteResult>")
	writeXML(w, b.String())
	return "DeleteObjects", http.StatusOK, ""
}

// --- Multipart family ---

func (s *MockServer) s3CreateMultipartUpload(w http.ResponseWriter, bucket, key string) (string, int, string) {
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<InitiateMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	b.WriteString("<Bucket>" + xmlEsc(bucket) + "</Bucket>")
	b.WriteString("<Key>" + xmlEsc(key) + "</Key>")
	b.WriteString("<UploadId>mock-upload-" + deterministicSuffix(bucket+"|"+key) + "</UploadId>")
	b.WriteString("</InitiateMultipartUploadResult>")
	writeXML(w, b.String())
	return "CreateMultipartUpload", http.StatusOK, ""
}

func (s *MockServer) s3UploadPart(w http.ResponseWriter, q map[string][]string) (string, int, string) {
	w.Header().Set("ETag", `"part-`+first(q, "partNumber")+`"`)
	w.WriteHeader(http.StatusOK)
	return "UploadPart", http.StatusOK, ""
}

func (s *MockServer) s3CompleteMultipartUpload(w http.ResponseWriter, bucket, key string) (string, int, string) {
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<CompleteMultipartUploadResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	b.WriteString("<Location>https://" + xmlEsc(bucket) + ".s3.amazonaws.com/" + xmlEsc(key) + "</Location>")
	b.WriteString("<Bucket>" + xmlEsc(bucket) + "</Bucket>")
	b.WriteString("<Key>" + xmlEsc(key) + "</Key>")
	b.WriteString("<ETag>&quot;etag-" + xmlEsc(key) + "&quot;</ETag>")
	b.WriteString("</CompleteMultipartUploadResult>")
	writeXML(w, b.String())
	return "CompleteMultipartUpload", http.StatusOK, ""
}

func (s *MockServer) s3AbortMultipartUpload(w http.ResponseWriter) (string, int, string) {
	w.WriteHeader(http.StatusNoContent)
	return "AbortMultipartUpload", http.StatusNoContent, ""
}

// writeS3ErrorXML writes an S3 restXml error: the bare <Error> root the S3
// deserializer expects (not the awsQuery <ErrorResponse> wrapper), with the
// Code the SDK maps to the typed error (NoSuchKey, NoSuchBucket, …).
func writeS3ErrorXML(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, xml.Header+
		"<Error><Code>"+xmlEsc(code)+"</Code><Message>"+xmlEsc(message)+
		"</Message><RequestId>mock-request</RequestId></Error>")
}

func first(q map[string][]string, key string) string {
	if v := q[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func xmlEsc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
