// Adapted from go-orbit's site theme (Apache-2.0, same author).
import DefaultTheme from 'vitepress/theme';
import type { Theme } from 'vitepress';

// The fonts of the Cirrus web interface, self-hosted.
import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';

import './custom.css';

export default {
  extends: DefaultTheme,
} satisfies Theme;
