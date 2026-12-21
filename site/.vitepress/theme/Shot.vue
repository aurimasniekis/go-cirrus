<script setup lang="ts">
// Adapted from go-orbit's site/.vitepress/theme/Shot.vue (Apache-2.0, same author).
import { computed } from 'vue';
import { withBase } from 'vitepress';

// A screenshot from public/screenshots: a capture of the real web interface on invented data (`make shots`). The web
// interface is dark only, so there is one image per shot. Names that start with "phone-" are 390 px wide captures at
// twice the pixels and are shown narrow.
const props = defineProps<{ name: string; alt: string; caption?: string }>();
const phone = computed(() => props.name.startsWith('phone-'));
</script>

<template>
  <figure class="cirrus-shot" :class="{ 'cirrus-shot-phone': phone }">
    <img
      :src="withBase(`/screenshots/${name}.png`)"
      :alt="alt"
      loading="lazy"
      :width="phone ? 780 : 1440"
      :height="phone ? 1688 : 900"
    />
    <figcaption v-if="caption">{{ caption }}</figcaption>
  </figure>
</template>
