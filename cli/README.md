# cli

The `airswipe` command. Needs Node (for npm) and Go to build. Run `../go-ios/setup.sh` once, then:

```sh
npm install
npm run build      # dist/airswipe and dist/airswiped, which must stay together
npm test           # builds, then tests without a phone
dist/airswipe --help
```
