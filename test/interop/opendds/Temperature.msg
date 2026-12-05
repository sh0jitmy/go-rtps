# ROS 2 .msg compatible schema for OpenDDS / go-rtps interop
# @appendable
uint8 STATUS_OK=0
string<=64 sensor_id       # @key
float64 temperature_c
string<=128 operator_token # @sensitive
uint8[<=64] raw_bytes
