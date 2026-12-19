const commonJS = process.env.NODE_ENV === 'legacy';

module.exports = {
    presets: [
        ['@babel/preset-env', {
            targets: { node: '16' },
            modules: commonJS ? 'commonjs' : false,
        }],
        '@babel/preset-typescript',
    ],
    // Keep require('@reactenv/webpack') directly constructible.
    plugins: commonJS ? ['add-module-exports'] : [],
};
