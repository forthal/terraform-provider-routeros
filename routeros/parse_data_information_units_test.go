package routeros

import "testing"

func TestParseBitValue(t *testing.T) {

	tests := []struct {
		name    string
		arg     string
		want    uint64
		wantErr bool
	}{
		{"Positive #1", "30M", 30000000, false},
		{"Positive #2", "30", 30, false},
		{"Positive #3", "3E", 3000000000000000000, false},
		{"Positive #4", "10Mbps", 10000000, false},
		{"Positive #5", "37050k", 37050000, false},
		{"Positive #6", "37050K", 37050000, false},
		{"Negative #1", "30A", 0, true},
		{"Negative #2", "30.", 0, true},
		// As RouterOS 7.25.3 stores them for max-limit of a queue.
		{"fraction", "1.5M", 1500000, false},
		{"fraction only", ".5k", 500, false},
		{"fraction cut down", "1.2345k", 1234, false},
		{"fraction without a unit", "1.9", 1, false},
		{"hexadecimal", "0x10", 16, false},
		{"hexadecimal E", "0x1E", 30, false},
		{"hexadecimal with a unit", "0x10k", 16000, false},
		{"plus", "+10", 10, false},
		{"space", " 10", 10, false},
		{"leading zero", "010", 10, false},
		{"octal", "010k", 8000, false},
		{"octal fraction", "010.5k", 8625, false},
		{"zero", "0", 0, false},
		{"minus zero", "-0", 0, false},
		{"zero 0x", "0x", 0, false},
		{"cut to 64 bits", "20000P", 1553255926290448384, false},
		{"no octal", "08k", 0, true},
		{"plus with a unit", "+10k", 0, true},
		{"space with a unit", " 1.5M", 0, true},
		{"capital X", "0XA", 0, true},
		{"negative", "-1", 0, true},
		{"empty", "", 0, true},
		{"unit only", "k", 0, true},
		{"Negative #3", "30Mb", 0, true},
		{"Negative #4", "30m", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseBitValues(tt.arg)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseBitValue() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ParseBitValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseByteValue(t *testing.T) {

	tests := []struct {
		name    string
		arg     string
		want    uint64
		wantErr bool
	}{
		{"Positive #1", "64M", 67108864, false},
		{"Positive #2", "30", 30, false},
		{"Positive #3", "3E", 3458764513820540928, false},
		{"Negative #1", "30A", 0, true},
		{"Negative #2", "30.0", 0, true},
		{"Negative #3", "30Mb", 0, true},
		{"Negative #4", "30m", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseByteValues(tt.arg)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseByteValue() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ParseByteValue() = %v, want %v", got, tt.want)
			}
		})
	}
}
