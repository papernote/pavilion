# Administration

Administrators manage the server in the web app. Open **Administration** with the shield icon at the bottom of the side bar, or from your account menu on a phone.

You can manage people and limits, but you cannot read anyone's files.

## Invite people

1. Open the **Invites** tab and choose **Create invite**.
2. Choose how long it stays valid. The default is 7 days.
3. Copy the **Invite link** and send it to one person. It is shown only once and works once.

## Settings

<img src="images/admin-settings.png" width="700px" alt="Server settings">

| Setting | Default | What it does |
| --- | --- | --- |
| **Open registration** | Off | Anyone who can reach the server can make an account |
| **Public links** | On | Users can share with a link. Turning it off pauses all links. |
| **Longest life of public links, in days** | No limit | Ends links after this time, including existing ones |
| **Storage limit of new users, in GB** | No limit | Space for each new account |
| **Largest file, in GB** | No limit | Biggest file that can be uploaded |
| **Database backup every, in hours** | 24 | How often the database is backed up. Empty turns it off. |
| **Scheduled backups to keep** | 7 | Older scheduled backups are removed |

Choose **Save** after changing limits.

## Users

The menu next to each user lets you do these tasks.

| Task | Effect |
| --- | --- |
| **Change storage limit** | A lower limit deletes nothing |
| **Make administrator** | Gives the same rights as you |
| **Disable account** | Signs the user out and pauses their shares. Files are kept. |
| **Show API usage** | Shows their command line activity |

Accounts cannot be deleted, only disabled. You cannot reset a password. Users recover their account with their [recovery key](account.md).

## Other tabs

| Tab | What you find there |
| --- | --- |
| **Status** | Version, certificate date, number of users and free disk space |
| **External API** | Switch for the [command line](cli.md), all tokens and recent requests |
| **Security events** | Sign ins and security changes of all users |
| **Backups** | Database backups and a **Back up now** button |

Read [Backup and restore](backup.md) before you rely on the **Backups** tab.
