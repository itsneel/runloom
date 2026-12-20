package filenode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func amazon(
	ctx context.Context,
	c Connection,
	secret, key string,
	op Operation,
	limit int64,
) (Result, error) {
	client, err := amazonClient(ctx, c, secret)
	if err != nil {
		return Result{}, err
	}
	if op.probe && c.AuthMode == WorkloadIdentity {
		if _, err := client.Options().Credentials.Retrieve(ctx); err != nil {
			return Result{}, errors.Join(errAWSCredentials, err)
		}
	}
	result := Result{Path: op.Path}
	switch op.Action {
	case "read", "write":
		open := func(name string) (io.ReadCloser, error) {
			source := path.Join(c.Prefix, name)
			obj, err := client.GetObject(
				ctx,
				&s3.GetObjectInput{Bucket: &c.Container, Key: &source},
			)
			if err != nil {
				return nil, err
			}
			if obj.ContentLength != nil && *obj.ContentLength > limit {
				obj.Body.Close()
				return nil, ErrFileSize
			}
			return obj.Body, nil
		}
		put := func(body io.ReadSeeker) error {
			_, err := client.PutObject(
				ctx,
				&s3.PutObjectInput{Bucket: &c.Container, Key: &key, Body: body},
			)
			return err
		}
		return transfer(ctx, op, limit, open, put)
	case "delete":
		_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &c.Container, Key: &key})
		return result, err
	default:
		result.Entries = []string{}
		pages := s3.NewListObjectsV2Paginator(
			client,
			&s3.ListObjectsV2Input{
				Bucket:  &c.Container,
				Prefix:  &key,
				MaxKeys: aws.Int32(MaxEntries),
			},
		)
		for pages.HasMorePages() {
			out, err := pages.NextPage(ctx)
			if err != nil {
				return result, err
			}
			if op.probe {
				return result, nil
			}
			for _, o := range out.Contents {
				if !result.addEntry(op, strings.TrimPrefix(aws.ToString(o.Key), c.Prefix+"/")) {
					return result, nil
				}
			}
		}
		return result, nil
	}
}

func azure(
	ctx context.Context,
	c Connection,
	secret, key string,
	op Operation,
	limit int64,
) (Result, error) {
	client, err := azureClient(c, secret)
	if err != nil {
		return Result{}, err
	}
	result := Result{Path: op.Path}
	switch op.Action {
	case "read", "write":
		open := func(name string) (io.ReadCloser, error) {
			out, err := client.DownloadStream(ctx, c.Container, path.Join(c.Prefix, name), nil)
			if err != nil {
				return nil, err
			}
			if out.ContentLength != nil && *out.ContentLength > limit {
				out.Body.Close()
				return nil, ErrFileSize
			}
			return out.Body, nil
		}
		put := func(body io.ReadSeeker) error {
			_, err := client.UploadStream(ctx, c.Container, key, body, nil)
			return err
		}
		return transfer(ctx, op, limit, open, put)
	case "delete":
		_, err := client.DeleteBlob(ctx, c.Container, key, nil)
		return result, err
	default:
		result.Entries = []string{}
		max := int32(MaxEntries)
		pages := client.NewListBlobsFlatPager(
			c.Container,
			&azblob.ListBlobsFlatOptions{Prefix: &key, MaxResults: &max},
		)
		for pages.More() {
			out, err := pages.NextPage(ctx)
			if err != nil {
				return result, err
			}
			if op.probe {
				return result, nil
			}
			for _, b := range out.Segment.BlobItems {
				if b.Name != nil &&
					!result.addEntry(op, strings.TrimPrefix(*b.Name, c.Prefix+"/")) {
					return result, nil
				}
			}
		}
		return result, nil
	}
}

func amazonClient(ctx context.Context, c Connection, secret string) (*s3.Client, error) {
	if c.AuthMode == WorkloadIdentity {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(c.Region))
		if err != nil {
			return nil, err
		}
		return s3.NewFromConfig(cfg), nil
	}
	var cred struct {
		AccessKey string `json:"access_key_id"`
		SecretKey string `json:"secret_access_key"`
		Token     string `json:"session_token"`
	}
	if json.Unmarshal([]byte(secret), &cred) != nil || cred.AccessKey == "" ||
		cred.SecretKey == "" {
		return nil, errors.New("invalid S3 credential")
	}
	return s3.New(
		s3.Options{
			Region: c.Region,
			Credentials: aws.CredentialsProviderFunc(
				func(context.Context) (aws.Credentials, error) {
					return aws.Credentials{
						AccessKeyID:     cred.AccessKey,
						SecretAccessKey: cred.SecretKey,
						SessionToken:    cred.Token,
					}, nil
				},
			),
		},
	), nil
}

func azureClient(c Connection, secret string) (*azblob.Client, error) {
	endpoint := "https://" + c.Account + ".blob.core.windows.net/"
	if c.AuthMode == WorkloadIdentity {
		cred, err := azidentity.NewWorkloadIdentityCredential(nil)
		if err != nil {
			return nil, err
		}
		return azblob.NewClient(endpoint, cred, nil)
	}
	cred, err := azblob.NewSharedKeyCredential(c.Account, secret)
	if err != nil {
		return nil, errors.New("invalid Azure storage credential")
	}
	return azblob.NewClientWithSharedKeyCredential(endpoint, cred, nil)
}
