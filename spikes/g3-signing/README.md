# G3: sign WDA without Xcode

Signs an app with go-ios, using an App Store Connect API key and an existing development
certificate. If the profile file is missing, it creates the app ID and profile on the Apple
account. It never creates or revokes certificates.

```sh
../g1-go-connection/setup.sh     # once; fetches go-ios
go build -o g3 .
./g3 -h
```

Keep the `.p8`, `.p12`, password and profile outside this repo.
