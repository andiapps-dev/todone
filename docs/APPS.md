# Installing ToDone on your devices

ToDone is a web app first: opening your server in a browser and adding it to the Home Screen is all most people need.
Everything else here is optional.

## The web app (iPhone, Android, computer)

- **iPhone or iPad.** Open your server in Safari, tap **Share → Add to Home Screen**. Notifications only work for an app added
  this way.
- **Android.** Open it in Chrome and choose **Install app** (or **Add to Home screen**) from the menu.
- **Computer.** In Chrome or Edge, use the install icon at the right of the address bar. Safari on a Mac has **File → Add to Dock**.

It works offline: changes are kept on the device and sent when there is a connection. A browser tab works the same, minus
the Home Screen icon and, on iPhone, notifications.

Then open **Settings → This device** and turn reminders on to get notifications.

## Saving pages from your browser

The extension adds the page you are on, with its description, to a list such as "Watch later". It works in Chrome, Edge and
Brave. It is not in a web store; your own server hands it out.

1. In ToDone open **Settings → Connected apps → Manage integrations → Browser extension** and download the zip.
2. Unzip it to a folder that will stay where it is.
3. Open `chrome://extensions`, turn on **Developer mode**, choose **Load unpacked** and pick the folder.
4. Create an **access key** on the same page, open the extension and enter the server address and the key.

When a newer version is available the extension says so. Download it again, replace the files and press Reload on its card.

## Android voice app and watch

Download the APKs from the latest [release](https://github.com/andiapps-dev/todone/releases), or build them from source; see [android/README.md](../android/README.md). On Android the app also adds ToDone to the share
sheet, so "Share → ToDone" from any app saves a link as a task.

## Command line and scripts

`todone` is a small Go program that talks to the [REST API](API.md) with an access key:

```
go build -o todone ./cmd/todone
export TODONE_URL=https://todone.example.com TODONE_KEY=...    # or --url / --key
./todone lists
./todone add Groceries "Milk" --due 2027-01-05
```

Run `./todone` with no arguments for every command. Home Assistant and other tools use the API directly; the endpoints and an
OpenAPI file are in [API.md](API.md).
