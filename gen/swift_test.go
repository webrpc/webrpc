package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema/ridl"
)

func TestSwiftNameCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, schema, want string
	}{
		{
			"struct fields",
			"struct Item\n  - USDTBalance: string\n  - usdt_balance: string\n",
			"field Item.USDTBalance and field Item.usdt_balance both generate the Swift name usdtBalance",
		},
		{
			"plural acronym",
			"struct Item\n  - myNFTs: []string\n  - my_nfts: []string\n",
			"field Item.myNFTs and field Item.my_nfts both generate the Swift name myNfts",
		},
		{
			"enum members",
			"enum Kind: uint32\n  - USDTBalance\n  - USDT_BALANCE\n",
			"enum member Kind.USDTBalance and enum member Kind.USDT_BALANCE both generate the Swift name usdtBalance",
		},
		{
			"errors",
			"error 1001 TooManyNFTs \"too many\" HTTP 400\nerror 1002 TooMany_NFTs \"too many\" HTTP 400\n",
			"error TooManyNFTs and error TooMany_NFTs both generate the Swift name tooManyNfts",
		},
		{
			"error and fallback",
			"error 1001 Unknown \"unknown\" HTTP 400\n",
			"the generated fallback and error Unknown both generate the Swift name unknown",
		},
		{
			"methods",
			"service Items\n  - GetUSDTBalance()\n  - Get_USDT_Balance()\n",
			"method Items.GetUSDTBalance and method Items.Get_USDT_Balance both generate the Swift name getUsdtBalance",
		},
		{
			"arguments",
			"service Items\n  - Get(USDTBalance: string, usdt_balance: string)\n",
			"argument USDTBalance of Items.Get and argument usdt_balance of Items.Get both generate the Swift name usdtBalance",
		},
		{
			"outputs",
			"service Items\n  - Get() => (userID: uint64, user_id: uint64)\n",
			"output userID of Items.Get and output user_id of Items.Get both generate the Swift name userId",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + tc.schema)}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "swift", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), "swift generator error: "+tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}
