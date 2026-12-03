// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

// MinBootDiskGib is the smallest boot disk the API accepts on create, its default minimum.
const MinBootDiskGib = 50

// Disk is one disk of a fake VM.
type Disk struct {
	ID       string `json:"id"`
	Boot     bool   `json:"boot"`
	Position int    `json:"position"`
	SizeGib  int    `json:"sizeGib,omitempty"`
}

// PublicIP is one public address of a fake VM.
type PublicIP struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Primary bool   `json:"primary"`
}

// VM is a snapshot of a fake virtual machine.
type VM struct {
	ID               string
	Name             string
	Status           string
	VCPU             int
	RAMMiB           int
	Disks            []Disk
	PublicIPs        []PublicIP
	PlacementGroupID string
	VPCID            string
	ClusterID        string
	SSHKeyIDs        []string
	// Tags is what the API reports and PUT /v1/vms/{id}/tags replaces.
	Tags map[string]string
	// StagesResizes keeps a CPU or memory change pending until a restart.
	StagesResizes bool

	stagedVCPU, stagedRAM int
	// lease is held by the one write the VM is running.
	lease bool
	// lagging is how many more DELETEs answer 409 although the VM is stopped.
	lagging int
	// hiddenIPReads is how many more reads leave out the VM's public IP.
	hiddenIPReads int
	// staleIPReads is how many more reads still report staleIP, a released address.
	staleIPReads int
	staleIP      string
}

type vmStore struct {
	byID    map[string]*VM
	byKey   map[string]string
	next    int
	parts   int
	created time.Time
	// writes is every write request received, as "METHOD /path".
	writes     []string
	collisions int
	// ipLag is how many reads of a VM leave out a public IP just assigned to it.
	ipLag int
	// releaseLag is how many reads of a VM still report a public IP just released from it.
	releaseLag int
	// ghostDetach scripts the next detach to answer 404; true removes the address.
	ghostDetach *bool
}

func newVMStore() vmStore {
	return vmStore{
		byID:    map[string]*VM{},
		byKey:   map[string]string{},
		created: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func (s *Server) registerVMRoutes() {
	s.mux.HandleFunc("POST /v1/vms", s.createVM)
	s.mux.HandleFunc("GET /v1/vms/{id}", s.getVM)
	s.mux.HandleFunc("DELETE /v1/vms/{id}", s.deleteVM)
	s.mux.HandleFunc("POST /v1/vms/{id}/actions/rename", s.vmWrite(s.renameVM))
	s.mux.HandleFunc("POST /v1/vms/{id}/actions/resize", s.vmWrite(s.resizeVM))
	s.mux.HandleFunc("POST /v1/vms/{id}/actions/add-disk", s.vmWrite(s.addDisk))
	s.mux.HandleFunc("POST /v1/vms/{id}/actions/force-stop", s.vmWrite(s.forceStopVM))
	s.mux.HandleFunc("POST /v1/vms/{id}/actions/apply-pending-restart", s.vmWrite(s.restartVM))
	s.mux.HandleFunc("PUT /v1/vms/{id}/tags", s.setTags)
	s.mux.HandleFunc("GET /v1/vms/{id}/disks", s.listDisks)
	s.mux.HandleFunc("GET /v1/vms/{id}/public-ips", s.listPublicIPs)
	s.mux.HandleFunc("POST /v1/vms/{id}/public-ips", s.vmWrite(s.attachPublicIP))
	s.mux.HandleFunc("DELETE /v1/vms/{id}/public-ips/{ipId}", s.vmWrite(s.detachPublicIP))
	s.mux.HandleFunc("PUT /v1/placement-groups/{groupId}/members/{id}", s.vmWrite(s.addMember))
	s.mux.HandleFunc("DELETE /v1/placement-groups/{groupId}/members/{id}", s.vmWrite(s.removeMember))
}

func vmNotFound(w http.ResponseWriter, id string) {
	problem(w, http.StatusNotFound, "not-found", "Not Found", fmt.Sprintf("No such virtual machine %s.", id))
}

func busy(w http.ResponseWriter) {
	problem(w, http.StatusConflict, "conflict", "Conflict", "Another operation is in progress on this virtual machine.")
}

// vmWrite finds the VM, refuses a second write while one holds its lease and
// calls handle with s.mu held.
func (s *Server) vmWrite(handle func(http.ResponseWriter, *http.Request, *VM)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.vms.writes = append(s.vms.writes, r.Method+" "+r.URL.Path)
		vm, ok := s.vms.byID[r.PathValue("id")]
		if !ok {
			vmNotFound(w, r.PathValue("id"))
			return
		}
		if vm.lease {
			s.vms.collisions++
			busy(w)
			return
		}
		handle(w, r, vm)
	}
}

// startVMOperation takes the VM's lease for the length of an operation.
func (s *Server) startVMOperation(w http.ResponseWriter, vm *VM, kind string, created *target, effect func()) {
	vm.lease = true
	s.startOperation(w, &operation{
		Kind:    kind,
		Target:  &target{Type: "vm", ID: vm.ID},
		created: created,
		effect:  effect,
		release: func() { vm.lease = false },
	})
}

func (s *Server) newPartID(kind string) string {
	s.vms.parts++
	return fmt.Sprintf("%s-%d", kind, s.vms.parts)
}

func (s *Server) newPublicIP(primary bool) PublicIP {
	id := s.newPartID("ip")
	return PublicIP{ID: id, Address: fmt.Sprintf("203.0.113.%d", s.vms.parts), Primary: primary}
}

func (s *Server) createVM(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "The Idempotency-Key header is required.")
		return
	}
	var body struct {
		Name             string   `json:"name"`
		OSImageID        string   `json:"osImageId"`
		DatacenterSlug   string   `json:"datacenterSlug"`
		VPCID            string   `json:"vpcResourceId"`
		VCPU             int      `json:"vcpu"`
		RAMMiB           int      `json:"ramMib"`
		BootDiskGib      int      `json:"bootDiskGib"`
		ExtraDisksGib    []int    `json:"extraDisksGib"`
		PublicIP         bool     `json:"publicIp"`
		SSHKeyIDs        []string `json:"sshKeyIds"`
		PlacementGroupID string   `json:"placementGroupId"`
		TermsAccepted    bool     `json:"termsAccepted"`
		// Tags is nil when the body has none.
		Tags map[string]string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || body.OSImageID == "" ||
		body.DatacenterSlug == "" || body.VPCID == "" || body.VCPU < 1 || body.RAMMiB < 1 || body.BootDiskGib < 1 ||
		!body.TermsAccepted {
		problem(w, http.StatusUnprocessableEntity, "validation-failed", "Unprocessable Entity", "Invalid create body.")
		return
	}
	if body.BootDiskGib < MinBootDiskGib {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request",
			fmt.Sprintf("Validation failed: The boot disk must be at least %d GiB.", MinBootDiskGib))
		return
	}

	if err := validateTags(body.Tags); err != nil {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", err.Error())
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.vms.writes = append(s.vms.writes, r.Method+" "+r.URL.Path)
	if opID, ok := s.vms.byKey[key]; ok {
		w.Header().Set("Location", "/v1/operations/"+opID)
		writeJSON(w, http.StatusAccepted, map[string]string{"operationId": opID})
		return
	}
	s.vms.next++
	vm := &VM{
		ID:               fmt.Sprintf("vm-%d", s.vms.next),
		Name:             body.Name,
		Status:           "running",
		VCPU:             body.VCPU,
		RAMMiB:           body.RAMMiB,
		VPCID:            body.VPCID,
		SSHKeyIDs:        body.SSHKeyIDs,
		PlacementGroupID: body.PlacementGroupID,
		Tags:             body.Tags,
	}
	for i, size := range append([]int{body.BootDiskGib}, body.ExtraDisksGib...) {
		vm.Disks = append(vm.Disks, Disk{ID: s.newPartID("disk"), Boot: i == 0, Position: i, SizeGib: size})
	}
	if body.PublicIP {
		vm.PublicIPs = []PublicIP{s.newPublicIP(true)}
		vm.hiddenIPReads = s.vms.ipLag
	}
	// The VM is not readable until the operation records it.
	made := &target{Type: "vm", ID: vm.ID}
	s.startOperation(w, &operation{
		Kind:    OpVMCreate,
		Target:  made,
		created: made,
		effect: func() {
			vm.ID = made.ID
			s.vms.byID[vm.ID] = vm
		},
	})
	s.vms.byKey[key] = strings.TrimPrefix(w.Header().Get("Location"), "/v1/operations/")
}

func (s *Server) getVM(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vm, ok := s.vms.byID[r.PathValue("id")]
	if !ok {
		vmNotFound(w, r.PathValue("id"))
		return
	}
	disk := 0
	for _, d := range vm.Disks {
		disk += d.SizeGib
	}
	body := map[string]any{
		"id":        vm.ID,
		"name":      vm.Name,
		"slug":      strings.ToLower(vm.Name),
		"status":    vm.Status,
		"cpu":       map[string]int{"cores": vm.VCPU},
		"memory":    map[string]int{"totalMb": vm.RAMMiB},
		"disk":      map[string]int{"sizeGb": disk},
		"privateIp": "10.0.0.10",
		// Display values, unlike what the create body took.
		"image":      "Ubuntu 24.04 LTS",
		"datacenter": "Johannesburg 1",
		"vpcId":      vm.VPCID,
		"createdAt":  s.vms.created,
		// Always present, {} when there are none.
		"tags": tagsOrEmpty(vm.Tags),
	}
	if vm.staleIPReads > 0 {
		vm.staleIPReads--
		body["publicIp"] = vm.staleIP
	} else if vm.hiddenIPReads > 0 {
		vm.hiddenIPReads--
	} else if len(vm.PublicIPs) > 0 {
		body["publicIp"] = vm.PublicIPs[0].Address
	}
	if vm.PlacementGroupID != "" {
		body["placementGroupId"] = vm.PlacementGroupID
	}
	if vm.ClusterID != "" {
		body["kubernetesClusterId"] = vm.ClusterID
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) deleteVM(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vms.writes = append(s.vms.writes, r.Method+" "+r.URL.Path)
	if !s.paired(w, r) {
		return
	}
	vm, ok := s.vms.byID[r.PathValue("id")]
	if !ok {
		vmNotFound(w, r.PathValue("id"))
		return
	}
	if vm.lease {
		s.vms.collisions++
		busy(w)
		return
	}
	if (vm.Status != "stopped" && vm.Status != "unknown") || vm.lagging > 0 {
		vm.lagging = max(vm.lagging-1, 0)
		problem(w, http.StatusConflict, "conflict", "Conflict", "The virtual machine must be stopped before it is deleted.")
		return
	}
	s.startVMOperation(w, vm, OpVMDelete, nil, func() { delete(s.vms.byID, vm.ID) })
}

var (
	tagKey       = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$`)
	controlChars = regexp.MustCompile(`\p{Cc}`)
)

func tagsOrEmpty(tags map[string]string) map[string]string {
	if tags == nil {
		return map[string]string{}
	}
	return tags
}

// validateTags refuses what the API refuses: the whole request, naming the key.
// The API counts a value's length in UTF-16 units, as Java's String.length does.
func validateTags(tags map[string]string) error {
	if len(tags) > 50 {
		return fmt.Errorf("Validation failed: a VM has at most 50 tags, the request has %d.", len(tags))
	}
	for k, v := range tags {
		switch {
		case !tagKey.MatchString(k):
			return fmt.Errorf("Validation failed: the tag key %q is not valid.", k)
		case len(utf16.Encode([]rune(v))) > 255 || controlChars.MatchString(v):
			return fmt.Errorf("Validation failed: the value of tag %q is not valid.", k)
		}
	}
	return nil
}

// setTags replaces the tags of a VM. Like the real API it answers at once with
// the VM and takes no lease.
func (s *Server) setTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tags map[string]string `json:"tags"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Tags == nil {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "tags is required.")
		return
	}
	if err := validateTags(body.Tags); err != nil {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", err.Error())
		return
	}
	s.mu.Lock()
	s.vms.writes = append(s.vms.writes, r.Method+" "+r.URL.Path)
	vm, ok := s.vms.byID[r.PathValue("id")]
	if ok {
		vm.Tags = body.Tags
	}
	s.mu.Unlock()
	if !ok {
		vmNotFound(w, r.PathValue("id"))
		return
	}
	s.getVM(w, r)
}

func (s *Server) renameVM(w http.ResponseWriter, r *http.Request, vm *VM) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "name is required.")
		return
	}
	s.startVMOperation(w, vm, OpVMRename, nil, func() { vm.Name = body.Name })
}

func (s *Server) resizeVM(w http.ResponseWriter, r *http.Request, vm *VM) {
	var body struct {
		CPUs   *int `json:"cpus"`
		RAMMiB *int `json:"ramMib"`
		Disks  []struct {
			ID      string `json:"id"`
			SizeGib int    `json:"sizeGib"`
		} `json:"disks"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "Invalid resize body.")
		return
	}
	for _, change := range body.Disks {
		i := slices.IndexFunc(vm.Disks, func(d Disk) bool { return d.ID == change.ID })
		if i < 0 || change.SizeGib < vm.Disks[i].SizeGib {
			problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "Disks only grow.")
			return
		}
	}
	s.startVMOperation(w, vm, OpVMResize, nil, func() {
		if body.CPUs != nil {
			vm.stagedVCPU = *body.CPUs
		}
		if body.RAMMiB != nil {
			vm.stagedRAM = *body.RAMMiB
		}
		if !vm.StagesResizes {
			vm.applyStaged()
		}
		for _, change := range body.Disks {
			for i := range vm.Disks {
				if vm.Disks[i].ID == change.ID {
					vm.Disks[i].SizeGib = change.SizeGib
				}
			}
		}
	})
}

func (s *Server) addDisk(w http.ResponseWriter, r *http.Request, vm *VM) {
	var body struct {
		SizeGib int `json:"sizeGib"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SizeGib < 1 {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "sizeGib is required.")
		return
	}
	d := Disk{ID: s.newPartID("disk"), Position: len(vm.Disks), SizeGib: body.SizeGib}
	s.startVMOperation(w, vm, OpVMAddDisk, &target{Type: "disk", ID: d.ID}, func() { vm.Disks = append(vm.Disks, d) })
}

func (s *Server) forceStopVM(w http.ResponseWriter, _ *http.Request, vm *VM) {
	s.startVMOperation(w, vm, OpVMForceStop, nil, func() { vm.Status = "stopped" })
}

func (s *Server) restartVM(w http.ResponseWriter, _ *http.Request, vm *VM) {
	s.startVMOperation(w, vm, OpVMRestart, nil, func() {
		vm.Status = "running"
		vm.applyStaged()
	})
}

func (vm *VM) applyStaged() {
	if vm.stagedVCPU != 0 {
		vm.VCPU, vm.stagedVCPU = vm.stagedVCPU, 0
	}
	if vm.stagedRAM != 0 {
		vm.RAMMiB, vm.stagedRAM = vm.stagedRAM, 0
	}
}

func (s *Server) listDisks(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vm, ok := s.vms.byID[r.PathValue("id")]
	if !ok {
		vmNotFound(w, r.PathValue("id"))
		return
	}
	data := slices.Clone(vm.Disks)
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	writePage(w, r, data, s.maxPageSize, func(d Disk) string { return d.ID })
}

func (s *Server) listPublicIPs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vm, ok := s.vms.byID[r.PathValue("id")]
	if !ok {
		vmNotFound(w, r.PathValue("id"))
		return
	}
	data := append([]PublicIP{}, vm.PublicIPs...)
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	writePage(w, r, data, s.maxPageSize, func(ip PublicIP) string { return ip.ID })
}

func (s *Server) attachPublicIP(w http.ResponseWriter, r *http.Request, vm *VM) {
	ip := s.newPublicIP(len(vm.PublicIPs) == 0)
	s.startVMOperation(w, vm, OpPublicIPAttach, &target{Type: "public-ip", ID: ip.ID},
		func() {
			vm.PublicIPs = append(vm.PublicIPs, ip)
			vm.hiddenIPReads = s.vms.ipLag
		})
}

func (s *Server) detachPublicIP(w http.ResponseWriter, r *http.Request, vm *VM) {
	if !s.paired(w, r) {
		return
	}
	has := func(ip PublicIP) bool { return ip.ID == r.PathValue("ipId") }
	if s.vms.ghostDetach != nil {
		if *s.vms.ghostDetach {
			vm.PublicIPs = slices.DeleteFunc(vm.PublicIPs, has)
		}
		s.vms.ghostDetach = nil
		problem(w, http.StatusNotFound, "not-found", "Not Found", "No such public IP on this virtual machine.")
		return
	}
	if !slices.ContainsFunc(vm.PublicIPs, has) {
		problem(w, http.StatusNotFound, "not-found", "Not Found", "No such public IP on this virtual machine.")
		return
	}
	s.startVMOperation(w, vm, OpPublicIPDetach, nil, func() {
		for _, ip := range vm.PublicIPs {
			if has(ip) {
				vm.staleIP, vm.staleIPReads = ip.Address, s.vms.releaseLag
			}
		}
		vm.PublicIPs = slices.DeleteFunc(vm.PublicIPs, has)
	})
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request, vm *VM) {
	group := r.PathValue("groupId")
	if vm.PlacementGroupID != "" && vm.PlacementGroupID != group {
		problem(w, http.StatusConflict, "conflict", "Conflict", "The virtual machine is in another placement group.")
		return
	}
	vm.PlacementGroupID = group
	writeJSON(w, http.StatusOK, map[string]string{"id": group})
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, vm *VM) {
	if vm.PlacementGroupID != r.PathValue("groupId") {
		problem(w, http.StatusNotFound, "not-found", "Not Found", "Not a member of this placement group.")
		return
	}
	group := vm.PlacementGroupID
	vm.PlacementGroupID = ""
	writeJSON(w, http.StatusOK, map[string]string{"id": group})
}

// Collisions returns how many writes arrived while their VM was busy.
func (s *Server) Collisions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vms.collisions
}

// FailNextDetachWith404 makes the next public IP detach answer 404, after
// removing the address if gone is set.
func (s *Server) FailNextDetachWith404(gone bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vms.ghostDetach = &gone
}

// VM returns a snapshot of id, and whether it exists.
func (s *Server) VM(id string) (VM, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vm, ok := s.vms.byID[id]
	if !ok {
		return VM{}, false
	}
	c := *vm
	c.Disks, c.PublicIPs = slices.Clone(vm.Disks), slices.Clone(vm.PublicIPs)
	return c, true
}

// VMIDs returns the ids of the VMs that exist, sorted.
func (s *Server) VMIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.vms.byID))
	for id := range s.vms.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ChangeVM edits an existing VM behind the client's back.
func (s *Server) ChangeVM(id string, change func(*VM)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if vm, ok := s.vms.byID[id]; ok {
		change(vm)
	}
}

// LagPowerState makes the next n DELETEs of id answer 409 although it is stopped.
func (s *Server) LagPowerState(id string, n int) {
	s.ChangeVM(id, func(vm *VM) { vm.lagging = n })
}

// LagPublicIPs makes each public IP assigned from now on missing from the next
// n reads of its VM, as the platform reports it only a while after assigning it.
func (s *Server) LagPublicIPs(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vms.ipLag = n
}

// LagPublicIPRelease makes each public IP released from now on show in the
// next n reads of its VM, as the platform stops reporting it only a while after
// releasing it.
func (s *Server) LagPublicIPRelease(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vms.releaseLag = n
}

// RemoveVM deletes id out of band.
func (s *Server) RemoveVM(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vms.byID, id)
}

// Writes returns the VM write requests received so far, as "METHOD /path".
func (s *Server) Writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.vms.writes)
}
