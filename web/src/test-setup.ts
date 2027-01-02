import { configure } from "@testing-library/react";

// Test files run in parallel; under that load a page can take more than the
// default second to settle (the labeling page also pauses briefly to show the
// chosen label). Waiting longer only slows tests that would fail anyway.
configure({ asyncUtilTimeout: 5000 });

// jsdom has no layout, so nothing to measure.
window.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

// And nothing to scroll. In Chrome these return a promise, which an effect
// mustn't return in its turn.
window.scrollTo = () => Promise.resolve();
Element.prototype.scrollIntoView = () => Promise.resolve();
