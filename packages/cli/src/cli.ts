#!/usr/bin/env bun
import { runCli } from './app.js';

const exitCode = await runCli(process.argv.slice(2));
process.exit(exitCode);
