# Storage connection credentials

A Runloom team editor or admin can create a secret. A team admin configures the storage connection. Choose your provider below. The File node uses the saved connection when it runs.

## Amazon S3

1. Obtain an AWS access key for an identity authorized on the bucket. For listing, grant `s3:ListBucket` on the bucket. Grant `s3:GetObject`, `s3:PutObject`, or `s3:DeleteObject` on the relevant objects for the operations the workflow uses. A source-file write also reads the source object. [S3 operation permissions](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-with-s3-policy-actions.html)
2. In **Management → Secrets and variables**, choose **Add secret** and enter a secret name such as `reports-s3`. For **Secret value**, use a single line of JSON in this format. Replace the placeholders. When using temporary credentials, include `session_token` and replace the saved secret before those credentials expire.

   ```json
   {"access_key_id":"ACCESS_KEY_ID","secret_access_key":"SECRET_ACCESS_KEY"}
   ```

3. Select **Save secret**. In **Connections → Add storage connection**, choose **Amazon S3**, enter the bucket and AWS region, refresh the secret names, and select your secret.

## Azure Blob Storage

1. Obtain an access key for the intended storage account from the Azure portal. Runloom uses Shared Key authorization, which must be enabled on the account. Account keys have broad access. [Manage storage account keys](https://learn.microsoft.com/en-us/azure/storage/common/storage-account-keys-manage)
2. In **Management → Secrets and variables**, choose **Add secret** and enter a name such as `reports-azure`. Paste the account key itself into **Secret value** and save.
3. In **Connections → Add storage connection**, choose **Azure Blob Storage** and enter the storage account name and container. Refresh the secret names and select your saved secret.

## Google Cloud Storage

1. Choose a Google Cloud service account with access to the intended bucket. Grant `storage.objects.list` for listing, `storage.objects.get` for reading, `storage.objects.create` for writing, and `storage.objects.delete` for deletion or overwriting an existing object. A source-file write also needs read access. [Cloud Storage IAM permissions](https://cloud.google.com/storage/docs/access-control/iam-permissions)
2. Obtain a JSON key for that service account. Keep the private key on a trusted device. Convert the downloaded file to one line locally, preserving the escaped newlines inside the private key. For example, on macOS this command copies the compact JSON to the clipboard without displaying it. [Service account keys](https://cloud.google.com/iam/docs/keys-create-delete)

   ```sh
   jq -c . service-account.json | pbcopy
   ```

3. In **Management → Secrets and variables**, choose **Add secret** and enter a name such as `reports-gcs`, paste the compact JSON into **Secret value**, and save. The worker uses the public Google OAuth token endpoint and Cloud Storage API.
4. In **Connections → Add storage connection**, choose **Google Cloud Storage** and enter the bucket name. Refresh the secret names and select `reports-gcs`.

## Mounted NFS

Ask the operator for the mount name provisioned for your team. In **Connections → Add storage connection**, choose **Mounted NFS** and enter that name. The worker uses its mounted filesystem. Writes and deletes require a writable mount. [File operations and Helm mounts](file-operations.md)

## Save and use the connection

Enter a display name, set **Base path** (default `/`, the storage location root), and select **Save connection**. Enable **Allow writes and deletes** only if the workflow needs those operations. In a **File operation** node, select the connection, operation, relative path and allowed extensions. The worker inserts the Temporal run ID between the base path and the node path. A draft test calls the storage provider and can create or delete real files.

If a secret is missing from the selector, confirm you saved it in the same team and select **Refresh secret names**. A team admin can rotate credentials using **Edit secret** in the saved secrets table, entering a new value and confirming **Replace secret**. An access error at runtime can also indicate missing provider permissions, expired credentials, an incorrect bucket or account, or a read-only connection.

## Workload identity (keyless)

A team admin can select **Workload identity (keyless)** under **Authentication** for Amazon S3, Azure Blob Storage or Google Cloud Storage. Configure the location, base path and write access, save, then use **Test storage connection**. The test lists the base path using the Workflows API identity. File nodes use the worker identity. Run-history downloads use the API identity.

1. Configure a cloud identity for **both** the Workflows API and worker Kubernetes service accounts. Grant the required cloud storage permissions at the intended location. Use [EKS Pod Identity or IAM roles for service accounts](https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html), [Microsoft Entra Workload ID on AKS](https://learn.microsoft.com/en-us/azure/aks/workload-identity-overview), or [Workload Identity Federation for GKE](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/workload-identity). Amazon S3 uses the AWS SDK credential chain. Google uses Application Default Credentials. On those platforms, remove static credentials from the pod environment when using federation.
2. In Helm values, add a grant to `fileOperations.identityGrants` for the actual team ID, cloud location, base path and allowed access. Include `region` for S3 or `account` for Azure. The example below permits read-only access to the named directory and its descendants. Set `basePath: /` only to grant the whole location. A connection requesting writes requires `writable: true` in its grant and cloud permissions for writing and deleting.
3. For chart-created service accounts, put identity annotations in `fileOperations.identityServiceAccountAnnotations` to target the worker and Workflows API. EKS Pod Identity uses associations for the two accounts. For Azure, set `fileOperations.azureWorkloadIdentity: true` and use the `azure.workload.identity/client-id` service-account annotation with the federated identity's client ID. Apply the Helm upgrade after configuring the cloud trust relationship. If the service accounts have changed annotations, restart the two workloads so admission can inject their identity.
4. In Studio choose **Management → Connections → Add storage connection**, select the provider and workload identity, then save and test. If saving is denied, check the team ID, location, path and write access against the Helm grant. If testing fails, check that the API pod can obtain a cloud token and list the location. A successful listing verifies read/list access only.

```yaml
fileOperations:
  identityGrants:
    - team: "00000000-0000-4000-8000-000000000001"
      provider: s3
      region: us-east-1
      container: example-team-files
      basePath: reports
      writable: false
```

## Default and assigned cloud storage

1. A platform administrator opens **Platform → Workflow storage → Add storage location**. Choose **All teams · default workflow storage**, enter the S3 bucket and region, Azure storage account and container, or Google Cloud Storage bucket, then save. The Workflows API and worker each need cloud identity and network access to that location. Platform-managed connections require no Helm storage grant.
2. Each current and future team sees the connection in **Management → Connections**. New File nodes preselect the default. The server scopes every operation to `<base path>/<team ID>/<run ID>/`. A team cannot change its assigned location. To test with the API’s identity, a team admin clicks **Test storage connection**. This lists the team folder and does not create an object.
3. To add a second bucket, choose **Assign to one team** and select the team by name. Teams can have multiple connections. Choose separate buckets or non-overlapping folders when assigning locations to different teams. **Use as this team's default** overrides the instance default in the node picker. Existing nodes keep their selected connection ID. Assigned connections normally use `<base path>/<run ID>/`. For a read-only inbound feed, select **Read existing files directly under the base path** to list and read files already there.
4. To revoke a location, edit it and select **Disable this connection**. Subsequent operations, including run-history file downloads, check the current assignment. Restoring access to historical files requires the same location and object to remain available.
