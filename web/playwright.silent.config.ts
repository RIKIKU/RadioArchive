/// <reference types="node" />
import { defineConfig } from '@playwright/test';
import signin from './playwright.signin.config.ts';

// The silent sign-in check (R103; ADR 0066) against the sign-in stack's
// Authentik, with the API beside PagerArchive (PAGERARCHIVE_URL set):
// scripts/ci/e2e-signin.sh runs it after A33, as playwright.signin.config.ts
// does, but from silent-tests.
export default defineConfig({ ...signin, testDir: 'silent-tests' });
