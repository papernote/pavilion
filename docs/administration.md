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
| **Keeping trash forever** | On | Users can choose never to delete their trash. Turning it off sets those users to 90 days, counted from that moment. |
| **Longest life of public links, in days** | No limit | Ends links after this time, including existing ones |
| **Storage limit of new users, in GB** | No limit | Space for each new account |
| **Largest file, in GB** | No limit | Biggest file that can be uploaded |
| **Share of trash that counts towards storage** | 1 | From 0 to 1. At 0.5, a 2 GB file in the trash uses 1 GB. Restoring is refused if the file no longer fits. |
| **Database backup every, in hours** | 24 | How often the database is backed up. Empty turns it off. |
| **Scheduled backups to keep** | 7 | Older scheduled backups are removed |

Choose **Save** after changing limits.

## Users

The menu next to each user lets you do these tasks.

| Task | Effect |
| --- | --- |
| **Change storage limit** | A lower limit deletes nothing |
| **Make administrator** | Gives the same rights as you |
| **Disable account** | Signs the user out and pauses their shares. Files are kept, also those in the trash. |
| **Show API usage** | Shows their command line activity |
| **Delete account** | [Deletes the account](#delete-an-account) after 14 days |

You cannot reset a password. Users recover their account with their [recovery key](account.md).

## Delete an account

> **Warning:** A deleted account cannot be restored, not even with its recovery key. Only a [full backup](backup.md) brings it back, together with the rest of the server.

1. On the **Users** tab, open the menu next to the user and choose **Delete account**. Pavilion shows how many files and how much storage will be lost.
2. Type the username and your own password.
3. Choose **Schedule deletion**.

The account is deleted 14 days later, with all files, vaults, shares, devices and API tokens. Files that others shared with the user stay with their owners.

| Until then | What happens |
| --- | --- |
| The user | Can sign in and download files, unless the account is disabled. A notice shows the date and who scheduled it. |
| Administrators | See it on the **Status** and **Users** tabs. Any of them can choose **Cancel deletion**. |

These rules protect against mistakes and against a single stolen administrator account:

* Administrators cannot be deleted, including you. Remove their administrator rights first. The last administrator always stays.
* An administrator can schedule 5 deletions in 24 hours, and all administrators together 10. Cancelled ones count too.
* Scheduling, cancelling and deleting appear under **Security events**, also after the account is gone.
* If the server was off when a deletion was due, or you restored a backup, it waits another 3 days so that you can cancel it.

This cannot stop someone with direct access to the server's disk. They can delete or change everything at once, so limit who can sign in to the machine and keep [backups](backup.md) somewhere else.

Older database backups still contain the deleted account until they are removed. After the deletion, someone else can register the same username.

## Other tabs

| Tab | What you find there |
| --- | --- |
| **Status** | Version, certificate date, number of users, free disk space and scheduled deletions |
| **External API** | Switch for the [command line](cli.md), all tokens and recent requests |
| **Security events** | Sign ins and security changes of all users |
| **Backups** | Database backups and a **Back up now** button |

Read [Backup and restore](backup.md) before you rely on the **Backups** tab.
