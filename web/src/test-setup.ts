import { configure } from "@testing-library/react";

// Test files run in parallel; under that load a page can take more than the
// default second to settle (the labeling page also pauses briefly to show the
// chosen label). Waiting longer only slows tests that would fail anyway.
configure({ asyncUtilTimeout: 3000 });
