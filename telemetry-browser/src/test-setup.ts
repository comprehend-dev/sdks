// Polyfills for jsdom environment
import { TextEncoder, TextDecoder } from 'util';
import { randomUUID } from 'crypto';

(global as any).TextEncoder = TextEncoder;
(global as any).TextDecoder = TextDecoder;

// crypto.randomUUID polyfill for jsdom
Object.defineProperty(globalThis.crypto, 'randomUUID', {
    value: randomUUID,
    writable: true,
    configurable: true,
});