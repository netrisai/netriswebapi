# Netris Web API Go SDK

Go client library for the [Netris](https://www.netris.io/) Controller API. It covers sites, VPCs, VNets, IPAM, inventory, ports, links, BGP, NAT, L4 load balancers, server clusters, UFM topology and more, and it is the API layer used by [terraform-provider-netris](https://github.com/netrisai/terraform-provider-netris).

[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.26-blue)](go.mod)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

## Table of Contents

- [Features](#features)
- [Requirements](#requirements)
- [Installation](#installation)
- [Quick Start](#quick-start)
- [Authentication](#authentication)
- [Working with Responses](#working-with-responses)
- [Bulk Operations](#bulk-operations)
- [Controller Feature Detection](#controller-feature-detection)
- [Available Resources](#available-resources)
- [Usage Examples](#usage-examples)
- [Development](#development)
- [Project Structure](#project-structure)
- [Contributing](#contributing)
- [License](#license)
- [Support](#support)
- [Additional Resources](#additional-resources)

## Features

- **Comprehensive Resource Management**: CRUD operations for network resources, plus bulk operations for ports and links
- **Two API Versions**: Support for both V1 and V2 APIs
- **Type-Safe**: Strongly typed Go structs for resources
- **Session Management**: Cookie-based authentication with optional automatic re-login
- **Flexible Configuration**: Support for custom timeouts and TLS verification settings
- **Clean API**: Consistent patterns across all resource types

## Requirements

- Go 1.26 or newer
- Network access to a Netris Controller
- A Netris user, or an existing `connect.sid` session cookie

## Installation

The repository is a single Go module. Add it once, then import the client set you need:

```bash
go get github.com/netrisai/netriswebapi
```

```go
import netris "github.com/netrisai/netriswebapi/v2"
```

Resource types live in `github.com/netrisai/netriswebapi/v2/types/<resource>` (and `v1/types/<resource>` for the v1 client set).

## Quick Start

```go
package main

import (
	"fmt"
	"log"
	"os"

	netris "github.com/netrisai/netriswebapi/v2"
)

func main() {
	client, err := netris.Client(
		os.Getenv("NETRIS_ADDRESS"),
		os.Getenv("NETRIS_LOGIN"),
		os.Getenv("NETRIS_PASSWORD"),
		30,
	)
	if err != nil {
		log.Fatal(err)
	}

	if err := client.Client.LoginUser(); err != nil {
		log.Fatal(err)
	}

	sites, err := client.Site().Get()
	if err != nil {
		log.Fatal(err)
	}

	for _, s := range sites {
		fmt.Printf("%d\t%s\n", s.ID, s.Name)
	}
}
```

A complete program that reads server clusters and their resources is in [examples/servercluster_resources.go](examples/servercluster_resources.go).

## Authentication

The SDK authenticates with the controller's `connect.sid` session cookie. `client.Client` is the underlying `*http.HTTPCred`, which holds the session and all connection settings.

### Login and Password

```go
client, err := netris.Client(address, login, password, timeout)
if err != nil {
	log.Fatal(err)
}
if err := client.Client.LoginUser(); err != nil {
	log.Fatal(err)
}
```

`netris.Client` only builds the client; no request is sent until `LoginUser` is called.

### Existing Session Cookie

```go
client, err := netris.ClientWithCookie(address, sessionID, timeout)
```

`ClientWithCookie` is available in the v2 client set only. `client.Client.SetCookie(sessionID)` replaces the session on an existing client.

### Connection Settings

| Setting | Behavior |
|---------|----------|
| `timeout` | Per-request timeout in seconds. `0` means 5 seconds. |
| Address | A trailing `/` is removed. API paths are appended to it. |
| Redirects | `301` responses are followed up to 10 times (`HTTPCred.RedirectCount`). |
| Retries | Off by default. `client.Client.MaxRetries` sets how many times a request is repeated after a temporary error, with exponential backoff limited by `client.Client.RetryMaxWait` (default 30 seconds). `GET`, `DELETE` and login are repeated after `502`, `503`, `504`, timeouts and connection errors. `POST` and `PUT` are repeated only when the connection could not be opened or the controller answered `503` with its maintenance page. A repeated `DELETE` treats `404` as success. Bulk and lookup requests are never repeated. |
| TLS | Certificates are verified. `client.Client.InsecureVerify(true)` disables verification; use it only against development controllers. |

### Session Checks

```go
if err := client.Client.CheckAuth(); err != nil {
	log.Println("session is not valid:", err)
}

go client.Client.CheckAuthWithInterval()
```

`CheckAuth` returns `nil` when the session is valid. `CheckAuthWithInterval` never returns: every 5 seconds it checks the session and calls `LoginUser` when the check fails, logging errors through logrus. Run it in its own goroutine, and only on clients created with a login and password.

## Working with Responses

Read and write methods report failures differently.

**Read methods** (`Get`, `GetByID`, `GetBy...`) return typed values. A non-`200` response is returned as an `error`.

**Write methods** (`Add`, `Update`, `Delete` and similar) return `http.HTTPReply`, the raw response. The returned `error` covers only transport and encoding failures: a validation or permission error from the controller comes back with `err == nil`, so check `StatusCode` yourself.

```go
import (
	"github.com/netrisai/netriswebapi/http"
	"github.com/netrisai/netriswebapi/v2/types/site"
)

reply, err := client.Site().Add(&site.Site{
	Name:      "datacenter-east",
	PublicAsn: 65001,
	RohAsn:    4200000000,
	VMAsn:     4200000001,
	AclPolicy: "permit",
	VlanRange: "2-3999",
})
if err != nil {
	log.Fatal(err)
}
if reply.StatusCode != 200 {
	log.Fatalf("create site: HTTP %d: %s", reply.StatusCode, reply.Data)
}

resp, err := reply.Parse()
if err != nil {
	log.Fatal(err)
}

var created struct {
	ID int `json:"id"`
}
if err := http.Decode(resp.Data, &created); err != nil {
	log.Fatal(err)
}
```

`reply.Parse()` decodes the controller's response envelope into `*http.APIResponse`:

| Field | Description |
|-------|-------------|
| `Data` | Response payload as `interface{}`; decode it with `http.Decode` |
| `Message` | Message from the controller |
| `IsSuccess` | Success flag set by the controller |
| `Errors` | `Name` and `Error` of a failure |
| `Meta` | `APIVersion`, `StatusCode`, `TotalDocs` |

## Bulk Operations

Ports and links can be created, updated and deleted in one request. Bulk methods return `*http.BulkReply` with one result per item.

| Client | Methods |
|--------|---------|
| `client.Port()` | `CreateBulk`, `UpdateBulk`, `DeleteBulk` |
| `client.Link()` | `AddBulk`, `UpdateBulk`, `DeleteBulk` |

With `atomic` set to `true` the controller applies all items or none of them; `Meta.RolledBack` reports a rollback.

```go
import "github.com/netrisai/netriswebapi/v2/types/port"

result, err := client.Port().UpdateBulk([]*port.PortBulkItem{
	{SwitchID: 5, Port: "swp1", PortUpdate: port.PortUpdate{Description: "uplink", Mtu: 9000}},
	{SwitchID: 5, Port: "swp2", PortUpdate: port.PortUpdate{Description: "uplink", Mtu: 9000}},
}, true)
if err != nil {
	log.Fatal(err)
}

fmt.Printf("succeeded=%d failed=%d rolledBack=%t\n",
	result.Meta.Succeeded, result.Meta.Failed, result.Meta.RolledBack)
for _, r := range result.Results {
	if r.Failed() {
		fmt.Printf("item %d: %s\n", r.Index, r.Error())
	}
}
```

As with single writes, a non-`2xx` bulk response is not returned as an `error`. Check `result.StatusCode`; when the body is not JSON, it is kept in `result.Message` and `result.Raw`.

## Controller Feature Detection

Some methods call endpoints that older controllers do not have. They return sentinel errors so callers can fall back:

| Method | Error when unsupported | Fallback |
|--------|------------------------|----------|
| `Link().Lookup(ports, ids)` | `link.ErrLookupUnsupported` (HTTP 404/405). Other failures return `*link.LookupError` with the status code and body. | `Link().Get()` |
| `Port().GetBySwIds(ids)` | `port.ErrSwitchListUnsupported` | `Port().GetBySwId(id)` per switch |

```go
links, err := client.Link().Lookup([]string{"swp1@leaf-01"}, nil)
if errors.Is(err, link.ErrLookupUnsupported) {
	links, err = client.Link().Get()
}
```

Ports are named `<port>@<switch>`.

## Available Resources

### V2 Client Set

`github.com/netrisai/netriswebapi/v2` is the client set to use. Resources marked *v1 types* are served by the v1 type packages and are exposed here so that one client set covers everything.

| Accessor | Resource | Types package |
|----------|----------|---------------|
| `Site()` | Sites | `v2/types/site` |
| `VPC()` | VPCs | `v2/types/vpc` |
| `VPCPeerings()` | VPC peerings | `v2/types/vpcpeerings` |
| `DynamicVPCGroup()` | Dynamic VPC groups and RADIUS settings | `v2/types/dynamicvpcgroup` |
| `VNet()` | VNets | `v2/types/vnet` |
| `VNetUnmanaged()` | Unmanaged VNets | `v2/types/vnetunmanaged` |
| `IPAM()` | Allocations, subnets, hosts, DHCP leases | `v2/types/ipam` |
| `IPReservation()` | IP reservations | `v2/types/ipreservation` |
| `VlanReservation()` | VLAN reservations | `v2/types/vlanreservation` |
| `DHCP()` | DHCP option sets | `v2/types/dhcp` |
| `Inventory()` | Switches, softgates, controllers, servers, profiles, NOS | `v2/types/inventory` |
| `Port()` | Switch ports, LAGs, port extensions, bulk operations | `v2/types/port` |
| `Link()` | Links, link lookup, bulk operations | `v2/types/link` |
| `BGP()` | BGP peers | `v2/types/bgp` |
| `NAT()` | NAT rules | `v2/types/nat` |
| `L4LB()` | L4 load balancers | `v2/types/l4lb` |
| `ROH()` | Routing on host | `v2/types/roh` |
| `ServerCluster()` | Server clusters | `v2/types/servercluster` |
| `ServerClusterTemplate()` | Server cluster templates | `v2/types/serverclustertemplate` |
| `Topology()` | UFM topology import and path queries | `v2/types/topology` |
| `Pkeyledger()` | UFM partition keys | `v2/types/pkeyledger` |
| `NVLinkledger()` | NVLink partitions | `v2/types/nvlinkledger` |
| `Version()` | Controller version | `v2/types/version` |
| `ACL()` | ACLs | v1 types: `v1/types/acl` |
| `ACL2()` | ACL 2.0 | v1 types: `v1/types/acl2` |
| `BGPObject()` | BGP objects | v1 types: `v1/types/bgpobject` |
| `GlobalSettings()` | Global settings | v1 types: `v1/types/gsetting` |
| `InventoryProfile()` | Inventory profiles | v1 types: `v1/types/inventoryprofile` |
| `Permission()` | Permission groups | v1 types: `v1/types/permission` |
| `PortGroup()` | Port groups | v1 types: `v1/types/portgroup` |
| `Route()` | Static routes | v1 types: `v1/types/route` |
| `RouteMap()` | Route maps | v1 types: `v1/types/routemap` |
| `Subnet()` | Subnets | v1 types: `v1/types/subnet` |
| `Tenant()` | Tenants | v1 types: `v1/types/tenant` |
| `User()` | Users | v1 types: `v1/types/user` |
| `UserRole()` | User roles | v1 types: `v1/types/userrole` |

### V1 Client Set

`github.com/netrisai/netriswebapi/v1` is the legacy client set. It exposes `Client` (no cookie constructor) and these accessors: `Site`, `GlobalSettings`, `L4LB`, `Subnet`, `Inventory`, `VNet`, `Port`, `Tenant`, `BGP`, `Route`, `User`, `Permission`, `UserRole`, `ACL`, `PortGroup`, `InventoryProfile`, `BGPObject`, `RouteMap`, `ACL2`, `GraphBoards` and `LoginWhitelist`. `GraphBoards` and `LoginWhitelist` are available only here. See [v1/api.go](v1/api.go).

## Usage Examples

### IPAM

```go
import "github.com/netrisai/netriswebapi/v2/types/ipam"

ipamClient := client.IPAM()

allocations, err := ipamClient.GetByVPC(vpcID)
subnets, err := ipamClient.GetSubnetsByVPC(vpcID)
hosts, err := ipamClient.GetHosts(subnetID)

reply, err := ipamClient.AddAllocation(&ipam.Allocation{
	Name:   "production",
	Prefix: "10.0.0.0/16",
	Vpc:    &ipam.IDName{ID: vpcID},
})

reply, err = ipamClient.Delete("allocation", allocationID) // or "subnet"
reply, err = ipamClient.DeleteDHCPLease([]int{100, 101, 102})
```

### Ports

```go
import "github.com/netrisai/netriswebapi/v2/types/port"

portClient := client.Port()

ports, err := portClient.GetBySwName("leaf-01")
ports, total, err := portClient.GetByParams(port.GetPortsOptions{Sites: []int{1}, PortName: "swp1"})

reply, err := portClient.Update(portID, &port.PortUpdate{
	Description: "server-01 eth0",
	Mtu:         9000,
	Tenant:      port.IDName{ID: 1},
})
```

### UFM Topology

```go
import "github.com/netrisai/netriswebapi/v2/types/topology"

topologyClient := client.Topology()

result, err := topologyClient.ImportUFMTopology("ufm-lab", []*topology.UFMImportLink{
	{
		SourceGUID:      "server-guid",
		DestinationGUID: "switch-guid",
		SourcePortName:  "server-port_mlx5_0",
	},
})

paths, err := topologyClient.GetUFMPath("server-a", "server-b")

uplinks, err := topologyClient.GetUFMPath("server-a")
```

`GetUFMPath` with two servers returns the equal-cost shortest paths between them; with one server it returns its uplink paths.

### Dynamic VPC Groups

```go
import "github.com/netrisai/netriswebapi/v2/types/dynamicvpcgroup"

reply, err := client.DynamicVPCGroup().Add(&dynamicvpcgroup.DynamicVPCGroupAdd{
	Name:          "dynamic-access",
	ResourceGroup: dynamicvpcgroup.IDName{ID: 1},
	RadiusServer:  "netris-hosted",
	Members: []dynamicvpcgroup.MemberWrite{
		{VPC: dynamicvpcgroup.IDName{ID: 10}},
		{VPC: dynamicvpcgroup.IDName{ID: 11}},
	},
})
```

`Update` requires the full member/user list, including IDs for existing users.
Users omitted from the list are removed. Empty passwords and server secrets keep
existing credentials.

### Inventory

```go
import "github.com/netrisai/netriswebapi/v2/types/inventory"

inventoryClient := client.Inventory()

hardware, err := inventoryClient.GetWithParams(inventory.InventoryGetParams{ShowLinks: true, Sites: []int64{1}})
device, err := inventoryClient.GetByID(deviceID)

installCmd, err := inventoryClient.GetHwInstallAgent(deviceID)

reply, err := inventoryClient.Delete("switch", deviceID)
```

Each hardware type has its own create and update methods: `AddSwitch`/`UpdateSwitch`, `AddSoftgate`/`UpdateSoftgate`, `AddController`/`UpdateController`, `AddServer`/`UpdateServer`, `AddEquinixMetal`/`UpdateEquinixMetal` and `AddPhoenixNapBMCServer`/`UpdatePhoenixNapBMCServer`. `Delete` and `DeleteByName` take the matching kind: `switch`, `softgate`, `controller`, `server`, `equinix_metal_server` or `phoenixnap_bmc_server`.

## Development

```bash
go build ./...
```

```bash
go vet ./...
```

```bash
go test ./...
```

Unit tests cover the bulk reply parsing in `http`, the bulk and lookup clients in `v2/types/link` and `v2/types/port` (against `httptest` servers), and request marshaling in `v2/types/servercluster`. They need no controller.

## Project Structure

```
netriswebapi/
├── http/                 # HTTP client, session handling, response and bulk types
│   └── addresses/        # API endpoint paths
│       ├── v1/
│       └── v2/
├── v1/                   # Legacy client set
│   ├── api.go            # Clientset and resource accessors
│   └── types/            # One package per resource
├── v2/                   # Current client set
│   ├── api.go            # Clientset and resource accessors
│   └── types/            # One package per resource
├── examples/             # Usage examples
├── netrisapi.go          # Root package
├── LICENSE               # Apache License 2.0
└── README.md             # This file
```

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE).

## Support

For issues, questions, or contributions, please visit the [GitHub repository](https://github.com/netrisai/netriswebapi).

## Additional Resources

- [Netris Documentation](https://www.netris.io/docs/)
