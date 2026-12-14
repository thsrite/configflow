package installer

// GeneratorFingerprint identifies this installer revision. L1 D3 extends the
// original release fingerprint with the rollback and credential-redaction shell artifacts
// (NUL, name, NUL, bytes in name order), then takes 32 SHA256 hex digits. Stored
// links from the older, unsafe installer revision are served as StaleScript.
// TestGeneratorFingerprintMatchesReleaseInputs checks every revision input.
const GeneratorFingerprint = "6c79fe059f3a009e5656c2c6eb598cf3"

const legacyInstallerFingerprint = "4c01744e968c8fa791638b5943d5a61c"
