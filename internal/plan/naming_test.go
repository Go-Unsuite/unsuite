package plan

import (
	"testing"

	_ "github.com/Go-Unsuite/unsuite/internal/testutil"
)

func TestNamesFollowGoConventions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ suite, file, fixture string }{
		{"RewardsSuite", "rewards", "rewardsFixture"},
		{"ApplicationTestSuite", "application", "applicationFixture"},
		{"ProviderRepositoryTestSuite", "provider_repository", "providerRepositoryFixture"},
		{"HTTPClientSuite", "http_client", "httpClientFixture"},
		{"S3StoreSuite", "s3_store", "s3StoreFixture"},
		{"URLSuite", "url", "urlFixture"},
		{"TestSuite", "test", "testFixture"},
		{"Suite", "suite", "suiteFixture"},
	} {
		stem := suiteStem(tc.suite)
		if got := snake(stem); got != tc.file {
			t.Errorf("%s file stem = %q, want %q", tc.suite, got, tc.file)
		}
		if got := lowerInitial(stem) + "Fixture"; got != tc.fixture {
			t.Errorf("%s fixture = %q, want %q", tc.suite, got, tc.fixture)
		}
	}
}
