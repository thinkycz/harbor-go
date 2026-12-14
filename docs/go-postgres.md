# Interactive Laravel Go deployments

In Harbor choose **Add project → Laravel Go + PostgreSQL**. Run the displayed command from the local application checkout, using the full path to the packaged Harbor binary if necessary. The saved server must use a trusted SSH host key and an interactive sudo account. This template targets Ubuntu ARM64 with nginx, Certbot already registered for webroot issuance, Node, npm and curl. Point the exact domain to this server first.

```sh
/path/to/harbor project:go --server=1 --owner=demoapp --domain=app.example.com --name=Demo --mode=check
```

- **check** validates local project identity and compares HEAD to the published branch. It does not install packages or contact sudo.
- **deploy** uploads a Git archive, installs Go 1.27.5, PostgreSQL and restic as needed, builds as the dedicated user, runs migrations and checks HTTPS. A failure during cutover returns to the preceding release if one exists. Review migration compatibility first. Code rollback does not revert database changes.
- **rollback** reactivates the last working release. Three release directories are retained. The first deployment has no rollback target.
- **backup** runs an additional encrypted local backup. The timer runs daily at 02:35 server time and keeps seven daily snapshots. The local repository and key live in /var/lib/harbor-go/OWNER. Arrange independent off-host storage before relying on recovery from disk loss.
- **verify** restores the latest backup to temporary storage and imports the database into a disposable local database as the application role. It drops the temporary database afterwards. Never overwrite the production database for a drill.
- **monitor** runs the restore drill and adds the HTTPS health route to an existing Harbor local monitor. Include this route when replacing its configuration.
- **renewal** enrolls the exact certificate in the existing Harbor deploy hook, checks the served leaf and runs a Certbot staging renewal test. Run this after the first deployment on servers using the Harbor renewal hook.
- **rotate** backs up before replacing the role password and restarting the app. Expect a brief interruption.

The root-owned shared .env starts with guest access. Configure a verified email provider before enabling accounts. AI and billing are disabled independently. The operator must keep credentials out of Git. The checkout needs an SSH origin. No GitHub key is installed on the server. Review Terminal jobs in Harbor activity.
