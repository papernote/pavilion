# Your account

Open **Settings** to manage your account. Most options on this page are on the **Security** tab.

<img src="images/security.png" width="700px" alt="The Security tab in Settings">

## Change your password

Next to **Password**, choose **Change**. Your other browsers are signed out.

Passkeys and API tokens keep working. If someone may have known your password, look through both lists and remove what you do not know. Passkeys are on the **Security** tab, tokens on the **API tokens** tab.

## Replace your recovery key

Do this if you lost the key or someone may have seen it. Next to **Recovery key**, choose **Replace** and follow the steps. The old key works until you finish.

## Forgot your password

1. On the sign in page, choose **Use your recovery key**.
2. Enter your username and recovery key. Spaces, dashes and capital letters do not matter.
3. Choose a new password.
4. Save the new recovery key that Pavilion shows you.
5. Choose **Recover account**.

Your files stay. For safety, recovery also removes your other devices, passkeys and API tokens, and turns off two factor sign in. Set them up again afterwards.

## Turn on two factor sign in

This asks for a code from your phone each time you sign in with a password.

1. Next to **Authenticator app**, choose **Turn on**.
2. Scan the picture with an authenticator app.
3. Enter the code and your password.

There are no backup codes. If you lose your phone, sign in with your recovery key.

## Add a passkey

A passkey lets you sign in with your fingerprint, face or screen lock. Choose **Add passkey**, give it a name and enter your password.

Passkeys only work if your server has a domain name, and only at that address. You can have up to 20.

## Lost or stolen device

1. Open the **Devices** tab.
2. Remove the device, or sign out its browser.
3. If someone may know your password, change it.
4. If someone may have opened your files on it, then use **Replace** next to **Vault key** on the **Security** tab. Do this after step 3, or they can sign in and get the new key.

Despite its name, **Vault key** is the main key of your account and has nothing to do with [vaults](vaults.md).

| Replacing it | |
| --- | --- |
| Protects | Files that you add from then on |
| Does not protect | Older files. Upload them again as new files. |
| Does not protect | Shares. The key pair that receives them stays the same, so someone who copied your old keys can still open what others share with you. |

If the vault key was replaced on another device, this browser asks for your password once.

## Check what happened

The **Activity** tab lists sign ins and security changes. If you see something you did not do, change your password, remove unknown devices, then replace the **Vault key**.

## Your account is scheduled for deletion

An [administrator](administration.md) can schedule your account for deletion. Every page then shows a notice with the date. Before that date, download what you want to keep, or ask an administrator to cancel the deletion.

## Theme and animations

The **Profile** tab lets you pick a dark, light or system theme and turn animations off.
