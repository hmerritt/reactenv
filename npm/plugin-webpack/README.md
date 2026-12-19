# @reactenv/webpack

The package contains [`reactenv`](https://github.com/hmerritt/reactenv) plugin for Webpack.

> See [`reactenv`](https://github.com/hmerritt/reactenv) repo for more information.

## Installation

```sh
# npm
npm i -D @reactenv/webpack
# yarn
yarn add -D @reactenv/webpack
# pnpm
pnpm add -D @reactenv/webpack
```

## Building from source

For development, we recommend Node.js 24.11+ and the Yarn version pinned in `package.json`.
Run `yarn install --immutable` and `yarn test` to build and check both module formats.
The plugin supports Node.js 16+ and Webpack `^5.97.1` at runtime.

## Usage

See [example webpack](https://github.com/hmerritt/reactenv/blob/master/examples/react-webpack/README.md) for an example project.

---

`webpack.config.js` import the webpack plugin `@reactenv/webpack`.

⚠️ This plugin cannot be used with `webpack.EnvironmentPlugin`. Remove it, and instead pass the same props into `@reactenv/webpack` as a replacement. ⚠️

```js
const ReactenvWebpackPlugin = require('@reactenv/webpack');

module.exports = {
    plugins: [new ReactenvWebpackPlugin({ ...process.env, ...dotenv.parsed })],
};
```
