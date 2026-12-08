package filenode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func amazon(ctx context.Context, c Connection, secret, key string, op Operation, data []byte) (Result, error) {
	var cred struct {
		AccessKey string `json:"access_key_id"`
		SecretKey string `json:"secret_access_key"`
		Token     string `json:"session_token"`
	}
	if json.Unmarshal([]byte(secret), &cred) != nil || cred.AccessKey == "" || cred.SecretKey == "" {
		return Result{}, errors.New("invalid S3 credential")
	}
	client := s3.New(s3.Options{Region: c.Region, Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: cred.AccessKey, SecretAccessKey: cred.SecretKey, SessionToken: cred.Token}, nil
	})})
	result := Result{Path: op.Path}
	switch op.Action {
	case "read":
		obj, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: &c.Container, Key: &key})
		if err != nil {
			return result, err
		}
		return ReadResult(op.Path, obj.Body)
	case "write":
		_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: &c.Container, Key: &key, Body: bytes.NewReader(data)})
		return result, err
	case "delete":
		_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &c.Container, Key: &key})
		return result, err
	default:
		result.Entries = []string{}
		out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: &c.Container, Prefix: &key, MaxKeys: aws.Int32(MaxEntries)})
		if err != nil {
			return result, err
		}
		for _, o := range out.Contents {
			result.Entries = append(result.Entries, strings.TrimPrefix(aws.ToString(o.Key), strings.TrimSuffix(c.Prefix, "/")+"/"))
		}
		result.Truncated = aws.ToBool(out.IsTruncated)
		return result, nil
	}
}
func azure(ctx context.Context, c Connection, secret, key string, op Operation, data []byte) (Result, error) {
	cred, err := azblob.NewSharedKeyCredential(c.Account, secret)
	if err != nil {
		return Result{}, errors.New("invalid Azure storage credential")
	}
	client, err := azblob.NewClientWithSharedKeyCredential("https://"+c.Account+".blob.core.windows.net/", cred, nil)
	if err != nil {
		return Result{}, err
	}
	result := Result{Path: op.Path}
	switch op.Action {
	case "read":
		out, err := client.DownloadStream(ctx, c.Container, key, nil)
		if err != nil {
			return result, err
		}
		return ReadResult(op.Path, out.Body)
	case "write":
		_, err := client.UploadBuffer(ctx, c.Container, key, data, nil)
		return result, err
	case "delete":
		_, err := client.DeleteBlob(ctx, c.Container, key, nil)
		return result, err
	default:
		result.Entries = []string{}
		max := int32(MaxEntries)
		out, err := client.NewListBlobsFlatPager(c.Container, &azblob.ListBlobsFlatOptions{Prefix: &key, MaxResults: &max}).NextPage(ctx)
		if err != nil {
			return result, err
		}
		for _, b := range out.Segment.BlobItems {
			if b.Name != nil {
				result.Entries = append(result.Entries, strings.TrimPrefix(*b.Name, strings.TrimSuffix(c.Prefix, "/")+"/"))
			}
		}
		result.Truncated = out.NextMarker != nil && *out.NextMarker != ""
		return result, nil
	}
}
