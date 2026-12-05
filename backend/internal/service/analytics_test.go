package service

import (
	"slices"
	"testing"
)

func TestRoundedPercent(t *testing.T) {
	cases := []struct {
		part, total, want int
	}{
		{0, 0, 0},
		{3, 0, 0},
		{0, 12, 0},
		{2, 7, 29}, // 28.57
		{3, 7, 43}, // 42.86
		{1, 8, 13}, // 12.5 -> half-up, as Math.round in the prototype
		{1, 3, 33}, // 33.3
		{12, 12, 100},
	}
	for _, tc := range cases {
		if got := roundedPercent(tc.part, tc.total); got != tc.want {
			t.Errorf("roundedPercent(%d, %d) = %d, want %d", tc.part, tc.total, got, tc.want)
		}
	}
}

func TestVisibleTaskScopes(t *testing.T) {
	cases := []struct {
		role    Role
		want    []string
		wantErr bool
	}{
		{RoleClinicOperator, []string{TaskScopeClinic}, false},
		{RoleClinicAdmin, []string{TaskScopeClinic}, false},
		{RoleTopMDTeam, []string{TaskScopeInternal}, false},
		{RoleTopMDSupport, nil, true},
		{Role("unknown"), nil, true},
	}
	for _, tc := range cases {
		got, err := visibleTaskScopes(tc.role)
		if (err != nil) != tc.wantErr {
			t.Fatalf("visibleTaskScopes(%s) err = %v, wantErr %v", tc.role, err, tc.wantErr)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("visibleTaskScopes(%s) = %v, want %v", tc.role, got, tc.want)
		}
	}
}

func TestProjectCounterTaskScopes(t *testing.T) {
	cases := []struct {
		role    Role
		want    []string
		wantErr bool
	}{
		{RoleClinicOperator, []string{TaskScopeClinic}, false},
		{RoleClinicAdmin, []string{TaskScopeClinic}, false},
		{RoleTopMDTeam, []string{TaskScopeClinic, TaskScopeInternal}, false},
		{RoleTopMDSupport, nil, true},
	}
	for _, tc := range cases {
		got, err := projectCounterTaskScopes(tc.role)
		if (err != nil) != tc.wantErr {
			t.Fatalf("projectCounterTaskScopes(%s) err = %v, wantErr %v", tc.role, err, tc.wantErr)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("projectCounterTaskScopes(%s) = %v, want %v", tc.role, got, tc.want)
		}
	}
}
