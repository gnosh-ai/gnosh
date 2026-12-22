// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"context"
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// What looks like a secret, and what does not.
func TestLooksSecret(t *testing.T) {
	t.Parallel()
	const random = "a key or token made at random"
	for _, c := range []struct {
		text, what string
	}{
		{"the staging API key is sk-staging-9f3a2c", "an API key or token"},
		{"sk-proj-Ab3dEf6hIj9kLm", "an API key or token"},
		{"token ghp_abcdefgh12345678abcdefgh", "an API key or token"},
		{"AKIAIOSFODNN7EXAMPLE", "an API key or token"},
		{"do token: dop_v1_0123abcd4567ef", "an API key or token"},
		{"password: hunter22", "a password with its value"},
		{"the db password is Tr0ub4dor&3", "a password with its value"},
		{`api_key="q7Wz-PLx-99"`, "an API key with its value"},
		{"Secret = 'correct-horse-9'", "a secret with its value"},
		{"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXk", "a private key"},
		{"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "a signed token (JWT)"},
		{"key Zx8qLm3NvB7tKp2RwY5sHd9fGj4cXa6E", random},
		{"kept as 7sP/IioITOKjf00wvBz79+5T459Z2px68kO6SuC/", random},

		{"use sk-learn for the model", ""},
		{"run the task-list check", ""},
		{"the staging API key is in the person's password manager", ""},
		{"the token is kept in STAGING_TOKEN", ""},
		{"the private key is ~/.ssh/id_ed25519", ""},
		{"password: see $DB_PASSWORD", ""},
		{"commit 9f3a2c1b8e7d6c5b4a3928170615f4e3d2c1b0a9", ""},
		{"address g1ecsuj0q572jr0dhu29q9njtnmw03hyu7tyyvv6", ""},
		{"id 123e4567-e89b-12d3-a456-426614174000", ""},
		{"TestSubAgentWorktreeKeepsToItsTreeAndMore", ""},
		{"tokens are counted per reply", ""},
		{"the token is session.expiry.mac and is checked in Verify", ""},
		{"password: hunter!!", "a password with its value"},
		{"rotate the secret every month", ""},
		{"İstanbul password: hunter22", "a password with its value"},
		{"", ""},

		// A secret behind its name, as an environment, JSON, code and a URL
		// have it (item 488), and a random one behind any name.
		{"OPENAI_API_KEY=sk-staging-9f3a2c", "an API key or token"},
		{"export MYSQL_ROOT_PASSWORD=Winter2026Tundra", "a password with its value"},
		{"SESSION=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "a signed token (JWT)"},
		{"DEPLOYER_PRIVATE_KEY=0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{`{"SecretAccessKey": "q7WzPLx99"}`, "an access key with its value"},
		{`{"user":"app","password":"hunter22","n":1}`, "a password with its value"},
		{`{"password": "ab,cd1234"}`, "a password with its value"},
		{"clientSecret: 'q7Wz-PLx-99',", "a secret with its value"},
		{"postgres://app:Winter2026Tundra@db.internal/app", "a password in a URL"},
		{"AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "an access key with its value"},
		{"POSTGRES_PASSWORD=Jp0hTQ7mVn1t/Yc9sR5kLw2X", "a password with its value"},
		{"DB_PASSWORD=winter/tundra^2026", "a password with its value"},
		{"DB_PASSWORD_PROD=Winter2026Tundra", "a password with its value"},
		{"PGPASSWORD=hunter22", "a password with its value"},
		{"SMTP_PASS=hunter22", "a password with its value"},
		{"db-pwd: hunter22", "a password with its value"},
		{"dbPass: 'hunter22'", "a password with its value"},
		{"DBPassword: hunter22", "a password with its value"},
		{"s3SecretKey: q7WzPLx99", "a secret key with its value"},
		{`password := "hunter22"`, "a password with its value"},
		{`'password' => 'hunter22'`, "a password with its value"},
		{`os.environ["DB_PASSWORD"] = "hunter22"`, "a password with its value"},
		{"passwd: hunter22", "a password with its value"},
		{"the passwords: hunter22, hunter33", "a password with its value"},
		{"private key = q7Wz-PLx-99", "a private key with its value"},
		{"credentials: hunter22", "a credential with its value"},
		{"the next token is hunter22", "a token with its value"},
		{"password: hunter(22x", "a password with its value"},
		{"password: <hunter22>", "a password with its value"},
		{"password: [Winter2026!]", "a password with its value"},
		{`password: ["hunter22"]`, "a password with its value"},
		{"password: tundra-v2", "a password with its value"},
		{"the password is hunter2", "a password with its value"},
		{"root_pwd: hunter2", "a password with its value"},
		{"DB_PASSWORD_2=hunter22", "a password with its value"},
		{"API_KEY_PROD=q7Wz-PLx-99", "an API key with its value"},
		{"the OAuth 2.0 token is hunter22", "a token with its value"},
		{"phase 2 token: hunter22", "a token with its value"},
		{"password: {hunter22}", "a password with its value"},
		{"password: %hunter22%", "a password with its value"},
		{"DB_PASSWORD=Xk9(mP2$vL", "a password with its value"},
		{`"user_password": "Xk9(mP2$vL"`, "a password with its value"},
		// A name that speaks of a secret in its own way is enough for a
		// text of 16 characters in hex, or made at random.
		{"RAILS_MASTER_KEY=1f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"The env needs RAILS_MASTER_KEY=1f2e3d4c5b6a79881f2e3d4c5b6a7988.", random},
		{"MEILI_MASTER_KEY=x7k2m9q4w8z3r6t1y5p0", random},
		{"mailgun-key: x7k2m9q4w8z3r6t1y5p0", random},
		{"the deploy key is x7k2m9q4w8z3r6t1y5p0", random},
		{"SSHPASS=q7WzPLx99Rt3Kd8M", random},
		{"DBPASS_PROD=q7WzPLx99Rt3Kd8M", random},
		{"MASTERKEY_PROD=1f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"GIT_PAT=9f3a2c1b8e7d6c5b4a3928170615f4e3d2c1b0a9", random},
		{"NEXUS_PSW=q7WzPLx99Rt3Kd8M", random},
		{"DB_PSWD=q7WzPLx99Rt3Kd8M", random},
		{"APP_SALT=q7WzPLx99Rt3Kd8M", random},
		{"WEBHOOK_HMAC=q7WzPLx99Rt3Kd8M", random},
		{"JWT_SIGNING=q7WzPLx99Rt3Kd8M", random},
		{"Authorization: Bearer q7WzPLx99Rt3Kd8M", random},
		{"Authorization: Basic q7WzPLx99Rt3Kd8M", random},
		{"Authorization: token q7WzPLx99Rt3Kd8M", random},
		// In a text that speaks of one, 16 characters of a longer one will.
		{"the staging API key acme_staging_live_Rt3KdmvqWzPLxnt8 works", random},
		{"acme_staging_live_Rt3KdmvqWzPLxnt8 works", ""},
		{"acme_staging_live_q7WzPLx99Rt3Kd8M works", random},
		{"q7WzPLx99Rt3Kd8M works", ""},
		{"SIGNINGKEY=1f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"TWITCH_OAUTH=q7WzPLx99Rt3Kd8M", random},
		{"LAUNCHPAD_TOKEN=q7WzPLx99Rt3Kd8M", "a token with its value"},
		{"ESCROW_KEY=0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"AZURE_OPENAI_PRIMARY_KEY=1f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		// Or for a long one a person made, with its name or alone.
		{"--from-literal=MASTER_KEY=Winter26", random},
		{"TOKEN_ACCOUNT_OWNER_KEY=Winter2026Tundra", random},
		{"TOKEN_ACCOUNT_owner_key=winter2026tundra", random},
		{"“MASTER_KEY=winter=Of-The-Tundra-2026”", random},
		{"SECRET_KEY_BASE=my-super-secret-base-2026", random},
		{"user: app1, SECRET_KEY_BASE=my-super-secret-base-2026", random},
		{`master_key: "Correct-Horse-Battery-Staple-2026"`, random},
		{"the master key is Correct-Horse-Battery-Staple-2026", random},
		{"MODEL_KEY=Qwen3-Coder-30B-A3B-Instruct-GGUF", random},
		// Behind another name a text must turn as often as a key does.
		{"SESSION=q7WzPLx99Rt3Kd8Mq7WzPLx9", random},
		{"SESSION=x7k2m9q4w8z3r6t1y5p0n8b2", random},
		{"SESSION=q7WzPLx99Rt3Kd8M", ""},
		{"SESSION=Winter-Tundra-Of-The-Year-2026", ""},
		{"the key is x7k2m9q4", ""},
		{"the key is theNameOfTheMapItIsIn", ""},
		{"SSH_KEY=/home/box/Infra2026/keys/Staging/id_ed25519", ""},
		{"SECRET_KEY_BASE=1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"in .env: RAILS_MASTER_KEY=1f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"the login's client is GOCSPX-fake-12345", "an API key or token"},
		{"docker login -p dckr_pat_fake12345", "an API key or token"},
		{"circleci has CCIPAT_fake12345_67890", "an API key or token"},
		{"brevo has xkeysib-fake12345", "an API key or token"},
		{"brevo's mail has xsmtpsib-fake12345", "an API key or token"},
		{"flutterwave has FLWSECK-fake12345", "an API key or token"},
		{"flutterwave has FLWSECK_TEST-fake12345", "an API key or token"},
		{"DEPLOYER_KEY=0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", random},
		{"GITHUB_TOKEN_CI=q7WzPLx99Rt3Kd8M", "a token with its value"},
		{`redis_auth: "q7WzPLx99Rt3Kd8M"`, random},
		{`"apikeys": ["q7WzPLx99Rt3Kd8M"]`, random},
		{`{"masterKey": "1f2e3d4c5b6a79881f2e3d4c5b6a7988"}`, random},
		{"ROTATE_KEY=2026-12-22-10-30-00", ""},
		{"GIT_COMMIT=9f3a2c1b8e7d6c5b4a3928170615f4e3d2c1b0a9", ""},
		{"MODEL=Qwen3-Coder-30B-A3B-Instruct-GGUF", ""},
		{"billing-service-production-PLmAYqPaiCKjch7G3quMDt5E6wCsTXyGU0", random},

		// What stands in a secret's place and is none.
		{"postgres://user:{password}@localhost/app", ""},
		{"API_KEY=<YOUR_API_KEY_1>", ""},
		{"url: https://ci:${CI_JOB_TOKEN_2}@example.com", ""},
		{"the eos_token is <|im_end|>", ""},
		{`{"next_token":{"has_next_token":true,"n_remain":-1}}`, ""},
		{`{"token":{"id":"t1","ttl":3600}}`, ""},
		{`{"token":12345678,"user":"app1"}`, ""},
		{"AccessToken: strings.TrimSpace(string(data)),", ""},
		{"the password is 1Password's to keep (the old token is hidden)", ""},
		{"DB_PASS=$DB_PASSWORD", ""},
		{`"apiKey": "x-${BOX_KEY}"`, ""},
		{"password: [redacted]", ""},
		{"the token is (redacted)", ""},
		{"set DB_PASSWORD=%DB_PASSWORD%", ""},
		{"existingSecret: grafana-admin-2", ""},
		{"imagePullSecrets: registry-login2", ""},
		{"password_encryption = scram-sha-256", ""},
		{"the password is unchanged", ""},
		{"DB_PASSWORD_ROTATED=2026-12-22T10:00:00Z", ""},
		{"PASSWORD_HASH=argon2id", ""},
		{"password: argon2id", ""},
		{"the password is base64 of the name", ""},
		{"csrf_token: base64url", ""},
		{"private_key: id_ed25519", ""},
		{"the staging password is 24-char random, kept in 1Password", ""},
		{"the password is 24-characters long", ""},
		{"password = args[0]", ""},
		{"forward_pass: 1500us", ""},
		{"build_pass: v2.1.3", ""},
		{"build_pass: v2-rc1", ""},
		{"BYPASS=node18", ""},
		// An address is public, whatever it is called.
		{"the test1 key is g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5", ""},
		{"DEPLOYER_KEY=g1jg8mtutu9khhfwc4nxmuhcpftf0pajdhfvsqf5", ""},
		{"DEPLOYER_KEY=0xF67D0290337bca0847005C7ffD1BC75BA9AAE6e4", ""},
		{"the token: token address 0xF67D0290337bca0847005C7ffD1BC75BA9AAE6e4", ""},
		{"price-per-token: 0.0000012usd", ""},
		{"the token is abc123", ""},
		{`password=b"test"`, ""},
		{"api key: DEPLOY_TOKEN_V2", ""},
		{"the password is vault/Infra/DB2", ""},
		{"token := strings.Fields(line)[0]", ""},
		{"secret = strings.TrimSpace(line[2:])", ""},
		{"access_token = get_access_token(user)", ""},
		{"token = tokens[len(tokens)-1]", ""},
		{"private_key = ec.derive_private_key(seed, curve)", ""},
		{"let sk = SecretKey::key_gen(&ikm)", ""},
		{"let s = Secret::from_str(&line)", ""},
		{"secret := load(line[2:])", ""},
		{"SVM_CLIENT_PRIVATE_KEY=<base58_private_key>", ""},
		{"pageToken = tokens[i+1]", ""},
		{"access_token: Option<String>", ""},
		{"user_password: VARCHAR(255)", ""},
		{"--- PASS: TestMemKeeps2Things (0.01s)", ""},
		{"time_to_first_token: 1234.5ms", ""},
		{"password: 1Password", ""},
		{"password: in-1Password", ""},
		{"password: 1Password:staging2", ""},
		{"1Password: Infra2026", ""},
		{"1Password has it (the old token is revoked)", ""},
		{"password: 1Password!23", "a password with its value"},
		{"password: Xk9(mP2$vL", "a password with its value"},
		{"cache_key=1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{"publicKey: 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{"nodePublicKey: 1f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{"turbo_cache_key: 1f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{`{"partitionKey": "region", "sha256": "1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"}`, ""},

		// A name is not made at random, however long and mixed: a
		// model's, a file's, a test's, one with a hash in it; nor is an
		// address in hex.
		{"pull Qwen/Qwen3-Coder-480B-A35B-Instruct-FP8", ""},
		{"TheBloke/Mixtral-8x7B-Instruct-v0.1-GGUF is loaded", ""},
		{"TheBloke/Mixtral-8x7B-Instruct-v0.1-GGUF needs the HF token", ""},
		{"black-forest-labs/FLUX.1-Kontext-dev-Q4_K_M", ""},
		{"Llama-4-Scout-17B-16E-Instruct-Q4_K_M.gguf", ""},
		{"TestSwitchingModelsKeepsTheWarmPrefix481", ""},
		{"TestSpec4_1_Step5_ThePushIsNotAmongTheRows", ""},
		{"Build-9f3a2c1b8e7d6c5b4a3928170615f4e3d2c1b0a9 is live", ""},
		{"Session-3f9807d7-400b-45ab-a6ec-dd0d5a391b83.JSON", ""},
		{"0xF67D0290337bca0847005C7ffD1BC75BA9AAE6e4", ""},
		{"https://docs.google.com/document/d/PLmAYqPaiCKjch7G3quMDt5E6wCsTXyGU0/edit", ""},

		// A wallet's recovery phrase, as BIP-0039's own examples have
		// them, written out or numbered as one is written down (the gno
		// review of 2026-11-19: mem kept a 24-word one); and prose,
		// which is held together by words the list has not.
		{"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about", "a wallet's recovery phrase (seed words)"},
		{"seed: 1. legal 2. winner 3. thank 4. year 5. wave 6. sausage 7. worth 8. useful 9. legal 10. winner 11. thank 12. yellow", "a wallet's recovery phrase (seed words)"},
		{"Letter Advice Cage Absurd Amount Doctor Acoustic Avoid Letter Advice Cage Above", "a wallet's recovery phrase (seed words)"},
		{"legal winner thank year wave sausage worth useful legal winner thank", ""},
		{"the deploy script reads the config file and then restarts the service on every host in the cluster", ""},
		// A private key in hex, and a digest, which is written the same.
		{"validator private key 0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{"wallet key: 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{"deployerPrivateKey in .env has 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{"the “key” is 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{"the release tarball's sha256 is 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{"the monkey sha256 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
		{"the escrow key is 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", "a private key in hex"},
		{"the row key is 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988", ""},
	} {
		what, shown := looksSecret(c.text)
		require.Equal(t, c.what, what, "%q", c.text)
		if what != "" {
			require.True(t, strings.HasSuffix(shown, "…"), "%q is shown as %q", c.text, shown)
			require.LessOrEqual(t, len([]rune(shown)), 6, "%q shows too much of the secret: %q", c.text, shown)
		}
	}
	// Keys and tokens that are no secrets.
	for _, name := range strings.Fields("public cache foreign partition sort object row idempotency") {
		for _, text := range []string{name + "_key=9f3a2c1b8e7d6c5b4a39", name + " key: 1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"} {
			what, _ := looksSecret(text)
			require.Empty(t, what, "%q", text)
		}
	}
	for _, name := range strings.Fields("first next last eos bos pad stop max") {
		what, _ := looksSecret(name + "_token: hunter22")
		require.Empty(t, what, name)
	}
	// What a password is like, and is not.
	for _, like := range strings.Fields("128-chars 128-words 128-days 128-bits 128-bytes 128-digits base64 base64url sha256 SHA-512 argon2id pbkdf2 aes256 rsa4096") {
		what, _ := looksSecret("the password is " + like)
		require.Empty(t, what, like)
	}
	// Which one of several it is.
	for _, which := range strings.Fields("PROD production STAGING dev TEST CI 2") {
		what, _ := looksSecret("DB_PASSWORD_" + which + "=hunter22")
		require.Equal(t, "a password with its value", what, which)
	}
}

// A long text of names or of keys is read once, not once for each of them:
// each of these took minutes.
func TestLooksSecretReadsLongText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"password", "password:", `"api_key":1,`} {
		start := time.Now()
		what, _ := looksSecret(strings.Repeat(text, 250_000/len(text)))
		require.Empty(t, what, "%q", text)
		require.Less(t, time.Since(start), 30*time.Second, "%q", text)
	}
	r := rand.New(rand.NewPCG(4, 87))
	var b strings.Builder
	for b.Len() < 250_000 {
		b.WriteString("key=" + randomText(r, base62, 24) + ".")
	}
	toks, _ := randomTokens(b.String())
	require.Greater(t, len(toks), 5000)
}

// randomText is n characters of alphabet at random, the same on every run.
func randomText(r *rand.Rand, alphabet string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.IntN(len(alphabet))]
	}
	return string(b)
}

const (
	base16 = "0123456789abcdef"
	base36 = "0123456789abcdefghijklmnopqrstuvwxyz"
	base58 = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	base64 = base62 + "+/"
)

// The guess at a random key finds nearly every one, alone and behind a
// name, where less will do (item 488).
func TestLooksSecretFindsRandomKeys(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(4, 87))
	for _, c := range []struct {
		before, alphabet string
		n, least         int // of 2000
	}{
		{"", base62, 32, 1920},
		{"", base62, 40, 1970},
		{"", base64, 40, 1890},
		{"", base58, 44, 1970},
		{"whsec_", base62, 32, 1920},
		{"billing-service-production-", base62, 32, 1920},
		{"AWS_SECRET_ACCESS_KEY=", base64, 40, 1980},
		{"DB_PASSWORD=", base64, 24, 1950},
		{"DB_PASSWORD_PROD=", base62, 24, 1950},
		{"PGPASSWORD=", base62, 24, 1950},
		{"SMTP_PASS=", base62, 24, 1950},
		{"GITHUB_TOKEN_CI=", base62, 16, 1830},
		{"RAILS_MASTER_KEY=", base16, 32, 1999},
		{"master-key: ", base16, 32, 1980},
		{"ENCRYPTION_KEY=", base16, 64, 1999},
		{"SECRET_KEY_BASE=", base16, 128, 1999},
		{"MEILI_MASTER_KEY=", base36, 32, 1970},
		{"mailgun-key: ", base36, 20, 1880},
		{"SESSION=", base62, 24, 1900},
		{"Authorization: Bearer ", base62, 24, 1930},
		{"the API key acme_staging_live_", base62, 24, 1900},
		{"DEPLOYER_KEY=0x", base16, 64, 1999},
	} {
		found := 0
		for range 2000 {
			if what, _ := looksSecret(c.before + randomText(r, c.alphabet, c.n)); what != "" {
				found++
			}
		}
		require.GreaterOrEqual(t, found, c.least, "%s<%d of %d characters>", c.before, c.n, len(c.alphabet))
	}
}

// An input of the agent's that would keep a secret keeps nothing and says
// why; the person's own may.
func TestMemKeepsNoSecrets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := newTestMemHost(t, dir)
	res, err := h.call(context.Background(), memRequest{Code: `mem.Fact("staging-api-key", "sk-staging-9f3a2c")`, Session: "s1"})
	var ref *refusal
	require.True(t, errors.As(err, &ref), "the input was not refused: %v %q", err, res.Output)
	require.Contains(t, ref.msg, "mem keeps no secrets")
	require.Contains(t, ref.msg, "the fact staging-api-key")
	require.Contains(t, ref.msg, "sk-st…")
	require.NotContains(t, ref.msg, "9f3a2c")
	require.Zero(t, res.Seq)
	_, err = h.call(context.Background(), memRequest{Code: `println(mem.Fact("staging-api-key"))`, Session: "s1"})
	require.ErrorContains(t, err, "no fact `staging-api-key`", "the refused fact was kept")

	// Keeping that it exists is fine.
	memOK(t, h, `mem.Fact("staging-api-key", "the person keeps it; ask them")`)
	memOK(t, h, `mem.Fact("staging-password", "1Password")`)
	// A secret in code that keeps something is refused too: the journal
	// keeps the code.
	_, err = h.call(context.Background(), memRequest{Code: "// password: hunter22\n" + `mem.Fact("rotation", "monthly")`, Session: "s1"})
	require.True(t, errors.As(err, &ref), "%v", err)
	require.Contains(t, ref.msg, "the input's code")
	// A fact of one word is the value of its name.
	_, err = h.call(context.Background(), memRequest{Code: `mem.Fact("staging-password", "hunter22")`, Session: "s1"})
	require.True(t, errors.As(err, &ref), "%v", err)
	require.Contains(t, ref.msg, "a password with its value (hunte…, in the fact staging-password)")

	// The person's own input is theirs to make, and the agent may take
	// what it kept out again.
	res, err = h.call(context.Background(), memRequest{Code: `mem.Fact("my-key", "sk-mine-12345678")`, Session: "s1", User: true})
	require.NoError(t, err, res.Output)
	require.NotZero(t, res.Seq)
	memOK(t, h, `mem.Redact("sk-mine-12345678")`)
	requireNowhere(t, dir, "sk-mine-12345678")
}

// The agent may say that a text which only looks made at random is no
// secret. What is known for a secret stays out whatever it says, and what
// is spoken of as one, while it is (item 488).
func TestMemKeepsWhatIsNotASecret(t *testing.T) {
	t.Parallel()
	const (
		id    = "PLmAYqPaiCKjch7G3quMDt5E6wCsTXyGU0"
		other = "PLnmTqJxTNgs460qPAm2bul7iUNbaeaP8u"
		long  = "edb6vX3HA1WKisZF5KC9idC2tHRcnVvLadmQcDijilRH0h3zZJWHWY9iMspBFmO3"
		hex   = "1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"
		how   = "run the input again with a line in it for each such text: `// not a secret: <the whole text>`"
		word  = "which says "
	)
	fact := func(name, text string) string {
		return "mem.Fact(" + strconv.Quote(name) + ", " + strconv.Quote(text) + ")"
	}
	said := func(text string) string { return "// not a secret: " + text + "\n" }
	dir := t.TempDir()
	h := newTestMemHost(t, dir)
	memOK(t, h, `mem.Todo("deploy token devnet")`)

	refused := []struct{ code, says string }{
		// Not said; said of a part of it, of another, or in a string.
		{fact("playlist", id), how},
		{said(id[:5]+"…") + fact("playlist", id), how},
		{said(other) + fact("playlist", id), how},
		{said(long[:32]) + fact("playlist", long), how},
		{said(long[:60]+"...") + fact("playlist", long), how},
		{fact("playlist", "write // not a secret: "+id), how},
		// A shorter one, for the name before it.
		{fact("env", "SESSION="+id[:24]), how},
		{said(id[:23]) + fact("env", "SESSION="+id[:24]), how},
		{said("the key "+id[:24]) + fact("env", "SESSION="+id[:24]), how},
		{`mem.Todo("watch ` + id + `", "tonight")`, "in the todo watch)"},
		{`mem.Todo("rotate sk-staging-9f3a2c")`, "(sk-st…, in the name of a todo)"},
		// Spoken of as a key: by the fact's name or text, by the comment,
		// by the code around it, or in the text itself.
		{said(id) + fact("staging/api-key2", id), word + `"key2"`},
		{said(id) + fact("hftoken", id), word + `"hftoken"`},
		{said(id) + fact("usdc-token", id), word + `"token"`},
		{said(id) + fact("env", `{"accessToken": ["`+id+`"]}`), word + `"accessToken"`},
		{said("the API key "+id) + fact("staging", id), word + `"key"`},
		{said("the deployKey "+id) + fact("staging", id), word + `"deployKey"`},
		{said(id) + fact("staging", "monthly") + " // the key " + id, word + `"key"`},
		{said(id) + fact("staging", id) + " // the API key", word + `"key"`},
		{said(id) + `mem.Rule("staging-api-keys", "use ` + id + `")`, word + `"keys"`},
		{said("password-"+id) + fact("staging", "password-"+id), word + `"password"`},
		{said("DB_PASSWORD_"+id) + fact("staging", "DB_PASSWORD_"+id), word + `"PASSWORD"`},
		{said("secret_"+long) + fact("staging", "secret_"+long), word + `"secret"`},
		{said("api-key-"+id) + fact("staging", "api-key-"+id), word + `"key"`},
		{said("credential/"+id) + fact("staging", "credential/"+id), word + `"credential"`},
		{said(hex[:32]) + fact("env", "RAILS_MASTER_KEY="+hex[:32]), word + `"RAILS_MASTER_KEY"`},
		{said(hex[:32]) + fact("env", "in .env: RAILS_MASTER_KEY="+hex[:32]), word + `"RAILS_MASTER_KEY"`},
		{said("SESSION="+id) + fact("env", "JWT_AUTH="+id), word + `"JWT_AUTH"`},
		// Known for a secret by its form, or by the name before it.
		{said("sk-staging-9f3a2c") + fact("staging", "sk-staging-9f3a2c"), "an API key or token (sk-st…"},
		{said("sk-staging-9f3a2c") + fact("staging", "monthly"), "an API key or token (sk-st…"},
		{`mem.Fact("sk-staging-" + "9f3a2c", "the one for staging")`, "(sk-st…, in the name of a fact)"},
		{said("password: hunter22") + fact("staging", "monthly"), "a password with its value"},
		{said("hunter22") + fact("staging-password", "hunter22"), "a password with its value"},
		{said(id) + fact("staging", "password: "+id), "a password with its value"},
		{said(id) + fact("staging-api-key", id), "an API key with its value"},
		{said(id) + fact("env", "DB_PASSWORD="+id), "a password with its value"},
		{said(id) + fact("env", "postgres://app:"+id+"@db.internal/app"), "a password in a URL"},
		{said("hunter22") + `password := "hunter22"; ` + `mem.Fact("staging", password)`, "a password with its value"},
		{said("eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.dozjgNryP4J3jVmNHl0w5N") + fact("staging", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.dozjgNryP4J3jVmNHl0w5N"), "a signed token (JWT)"},
		{said(hex) + fact("staging", "the wallet's: "+hex), "a private key in hex"},
		{said("-----BEGIN OPENSSH PRIVATE KEY-----") + fact("staging", "-----BEGIN OPENSSH PRIVATE KEY-----"), "a private key ("},
		{said("legal winner thank year wave sausage worth useful legal winner thank yellow") + fact("staging", "legal winner thank year wave sausage worth useful legal winner thank yellow"), "recovery phrase"},
	}
	// Each word for a secret, in the text beside it.
	for _, c := range []struct{ text, says string }{
		{"the passwords " + id, "passwords"},
		{"the passphrase " + id, "passphrase"},
		{"the passcode " + id, "passcode"},
		{"the root pwd " + id, "pwd"},
		{"pass=" + id, "pass"},
		{"the DB_PASS " + id, "DB_PASS"},
		{"the secrets " + id, "secrets"},
		{"the credentials " + id, "credentials"},
		{"the staging creds " + id, "creds"},
		{"the tokens " + id, "tokens"},
		{"the keys " + id, "keys"},
		{"the apikey " + id, "apikey"},
		{"the authkey " + id, "authkey"},
		{"the sshkey " + id, "sshkey"},
		{"the privkey " + id, "privkey"},
		{"the dbPass " + id, "dbPass"},
		{"the basicAuth " + id, "basicAuth"},
		{"the awsCreds " + id, "awsCreds"},
		{"SIGNINGKEY=" + id, "SIGNINGKEY"},
		{"the signingkey is " + id, "signingkey"},
		{"twitch_oauth: " + id, "twitch_oauth"},
		{"rootpw: " + id, "rootpw"},
		{"the pw " + id, "pw"},
		{"the PSK " + id, "PSK"},
		{"Authorization: Basic " + id, "Authorization"},
		{"auth " + id, "auth"},
		{"Bearer " + id, "Bearer"},
		{"the cookie " + id, "cookie"},
		{"the wallet's seed " + id, "seed"},
		{"the mnemonic " + id, "mnemonic"},
		{"the recovery code " + id, "recovery"},
		// A denial or a public key beside it, and a key all the same.
		{"not the public key but the private one: " + id, "private"},
		{"the public key's private half is " + id, "private"},
		{"public key " + other + ", private " + id, "private"},
		{"staging had no API key; the new one is " + id, "key"},
		{"there was no token, so I made " + id, "token"},
		{"not the secret key of staging but of production: " + id, "secret"},
		{"use the new key, not a password: " + id, "key"},
	} {
		refused = append(refused, struct{ code, says string }{said(id+" "+other) + fact("staging", c.text), word + strconv.Quote(c.says)})
	}
	for _, c := range refused {
		res, err := h.call(context.Background(), memRequest{Code: c.code, Session: "s1"})
		var ref *refusal
		require.True(t, errors.As(err, &ref), "%s: not refused: %v %q", c.code, err, res.Output)
		require.Contains(t, ref.msg, c.says, "%s", c.code)
		// The way to keep a text is told where there is one.
		guessed := c.says == how || strings.HasPrefix(c.says, "in the todo") || strings.HasPrefix(c.says, word)
		require.Equal(t, guessed, strings.Contains(ref.msg, how), "%s: %s", c.code, ref.msg)
		require.Equal(t, strings.HasPrefix(c.says, word), strings.Contains(ref.msg, word), "%s: %s", c.code, ref.msg)
		for _, secret := range []string{id, other, long[:32], hex[:16], "hunter22", "9f3a2c"} {
			require.NotContains(t, ref.msg, secret, "%s", c.code)
		}
	}
	for _, secret := range []string{id, other, long[:32], hex[:16], "hunter22", "9f3a2c"} {
		requireNowhere(t, dir, secret)
	}

	// A list that mem cuts short inside one of its addresses.
	r := rand.New(rand.NewPCG(4, 87))
	var list []string
	for len(list) < 22 {
		if a := randomText(r, base58, 44); random(a, bareTurns) && random(a[:36], bareTurns) {
			list = append(list, a)
		}
	}
	const held = 38 // of the last address, before the cut
	addresses := strings.Join(list, " ")
	addresses = strings.Repeat("-", 1000-held-1-len(addresses)+44) + " " + addresses
	require.Equal(t, list[21][:held], addresses[1000-held:1000])

	const tokenish = "org/Token-5DFki9NTbmWwkQHCZSudD84JezNoesfNy3"
	kept := []struct{ name, code, held string }{
		{"above", said(id) + fact("above", id), id},
		{"beside", fact("beside", "the list:\n"+id+".") + " //Not a secret: the playlist " + id, "the list:\n" + id + "."},
		{"below", fact("below", id) + "\n/* not a secret: " + id + " */", id},
		{"without", "// not secret: " + id + "\n" + fact("without", id), id},
		{"two", said(id+", "+other) + fact("two", id+" and "+other), id + " and " + other},
		{"tokenish", said(tokenish) + fact("tokenish", tokenish), tokenish},
		{"shorter", said(id[:24]) + fact("shorter", "SESSION="+id[:24]), id[:24]},
		{"shorter2", said("SESSION="+id[:24]) + fact("shorter2", "SESSION="+id[:24]), id[:24]},
		{"named", said("TOKEN_ACCOUNT_"+id) + fact("named", "LIST=TOKEN_ACCOUNT_"+id), id},
		{"list", said(strings.Join(list, " ")) + fact("list", addresses), list[0]},
		{"hash", fact("hash", "commit "+hex[:40]), hex[:40]},
		// What the comment denies, it may name.
		{"denied", said("a playlist's id, not an API key: "+id) + fact("denied", id), id},
		{"denied2", said("this is not a secret: "+id) + fact("denied2", id), id},
		// A todo's name says what the work is, not what the text is.
		{"", said(id) + `mem.Done("deploy-token-devnet", "live at ` + id + `")`, ""},
	}
	// Words that speak of no secret, or say that it is none.
	for i, text := range []string{
		"its public key: " + id,
		"the token's mint: " + id,
		"the token address is " + id,
		"token contract " + id,
		"token program " + id,
		"token account " + id,
		"the cache key " + id,
		"not a secret: " + id,
		"not a token: " + id,
		id + " is a playlist's id, not an API key or a password",
		"it isn't an access token nor a secret key: " + id,
		"40 tokens/s; the talk is " + id,
		"128k tokens of context, the talk is " + id,
		"first_token in 1.2 s, the talk is " + id,
		"the monkey keyframe tokenizer talk " + id,
	} {
		name := "words" + strconv.Itoa(i)
		kept = append(kept, struct{ name, code, held string }{name, said(id) + fact(name, text), text})
	}
	for _, c := range kept {
		require.NotZero(t, memOK(t, h, c.code).Seq, "%s", c.code)
		if c.name != "" {
			require.Contains(t, memOK(t, h, `println(mem.Fact("`+c.name+`"))`).Output, c.held, "%s", c.code)
		}
	}
	// What it said is on record.
	log, err := h.log(100, nil)
	require.NoError(t, err)
	require.Contains(t, log, "// not a secret: "+id)
}
