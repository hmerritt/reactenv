import { expect, test } from 'vitest';
import type { WebpackPluginInstance } from 'webpack';
import ESMPlugin from '@reactenv/webpack';
import CommonJSPlugin = require('@reactenv/webpack');

test.each([
    ['import', ESMPlugin],
    ['require', CommonJSPlugin],
] as const)('%s exposes a Webpack plugin constructor', (_, Plugin) => {
    const plugin: WebpackPluginInstance = new Plugin(['REACT_APP_API_URL']);
    expect(plugin.apply).toBeTypeOf('function');
});
