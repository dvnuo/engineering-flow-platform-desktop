package hosttools

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

// awsGlobalSTS is the address of AWS's sign-in the Portal names among the AWS
// connector's hosts, beside each region's its configuration names.
const awsGlobalSTS = "https://sts.amazonaws.com"

var awsRegionName = regexp.MustCompile(`^[a-z]{2}(?:-[a-z]+)+-\d{1,2}$`)

// withComputerSTS adds, to the addresses of a connector that signs in to AWS,
// the sign-in address of the region this computer names (AWS_DEFAULT_REGION,
// AWS_REGION). aws-auth signs an account with no region of its own in there,
// and only the app knows it; an address left out would go the way of the
// ones the proxy choice was not told of.
func withComputerSTS(hosts []string) []string {
	if !slices.Contains(hosts, awsGlobalSTS) {
		return hosts
	}
	out := slices.Clone(hosts)
	for _, name := range []string{"AWS_DEFAULT_REGION", "AWS_REGION"} {
		region := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
		if !awsRegionName.MatchString(region) {
			continue
		}
		domain := "amazonaws.com"
		if strings.HasPrefix(region, "cn-") {
			domain = "amazonaws.com.cn" // China's regions answer under a domain of their own
		}
		out = append(out, "https://sts."+region+"."+domain)
	}
	return unique(out)
}
