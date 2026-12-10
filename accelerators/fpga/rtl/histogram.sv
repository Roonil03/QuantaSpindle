module histogram #(
    parameter integer OPTIMIZED = 0
) (
    input  logic               clk,
    input  logic               rst,
    input  logic               cancel,
    input  logic               start_valid,
    output logic               start_ready,
    input  logic [20:0]        start_count,
    input  logic               in_valid,
    output logic               in_ready,
    input  logic signed [31:0] in_loss,
    input  logic               in_last,
    output logic               out_valid,
    input  logic               out_ready,
    output logic [7:0]         out_bin,
    output logic [20:0]        out_count,
    output logic               out_last,
    output logic               error_valid,
    input  logic               error_ready,
    output logic [2:0]         error_code,
    output logic [20:0]        accepted_count
);
    localparam logic [20:0] MAX_COUNT = 21'd1048576;
    localparam logic signed [31:0] MIN_LOSS = -32'sd8388608;
    localparam logic signed [31:0] MAX_LOSS =  32'sd8388608;
    localparam logic [2:0] BAD_COUNT = 3'd1;
    localparam logic [2:0] BAD_RANGE = 3'd2;
    localparam logic [2:0] BAD_FRAME = 3'd3;
    localparam logic [2:0] CANCELED = 3'd4;

    typedef enum logic [2:0] {
        IDLE, CLEAR, ACCEPT, UPDATE, OUTPUT_READ, OUTPUT_BEAT, ERROR
    } state_t;
    state_t state;

    logic [20:0] counters [0:255];
    logic [20:0] ram_read_data;
    logic [20:0] job_count;
    logic [7:0] index;
    logic [7:0] pending_bin;
    logic pending_last;
    logic write_pending;
    logic count_forwarded;
    logic [20:0] forwarded_count;

    logic running;
    logic [7:0] input_bin, ram_read_bin, ram_write_bin;
    logic [20:0] ram_write_data, update_count;
    logic ram_read, ram_write, ram_forward;
    logic range_error, frame_error;

    assign running = !rst && !cancel;
    assign start_ready = (state == IDLE) && running;
    assign in_ready = (state == ACCEPT) && running;
    assign out_valid = (state == OUTPUT_BEAT) && running;
    assign out_bin = index;
    assign out_count = ram_read_data;
    assign out_last = (&index);
    assign error_valid = (state == ERROR) && !rst;

    assign range_error = (in_loss < MIN_LOSS) || (in_loss > MAX_LOSS);
    assign frame_error = in_last != (accepted_count == job_count - 1'b1);
    // The signed integer part rounds down. Bias it by 128 to index the bins.
    assign input_bin = (in_loss == MAX_LOSS) ? 8'd255 : (in_loss[23:16] ^ 8'h80);

    assign ram_read = running && ((state == OUTPUT_READ) ||
        (in_valid && in_ready && !range_error && !frame_error));
    assign ram_read_bin = (state == OUTPUT_READ) ? index : input_bin;
    assign ram_write = running && ((state == CLEAR) ||
        ((OPTIMIZED != 0) ? write_pending : (state == UPDATE)));
    assign ram_write_bin = (state == CLEAR) ? index : pending_bin;
    assign update_count = ((OPTIMIZED != 0) && count_forwarded) ? forwarded_count : ram_read_data;
    assign ram_write_data = (state == CLEAR) ? 21'd0 : (update_count + 1'b1);

    // Repeated hits use the value being written, avoiding a same-address RAM read/write.
    assign ram_forward = (OPTIMIZED != 0) && ram_read && ram_write && (ram_read_bin == ram_write_bin);

    // Sequential clearing preserves block RAM inference and isolates each frame.
    always_ff @(posedge clk) begin
        if (ram_read && !ram_forward)
            ram_read_data <= counters[ram_read_bin];
        if (ram_write)
            counters[ram_write_bin] <= ram_write_data;
        if (ram_read)
            count_forwarded <= ram_forward;
        if (ram_forward)
            forwarded_count <= ram_write_data;
    end

    always_ff @(posedge clk) begin
        if (rst) begin
            state <= IDLE;
            error_code <= 3'd0;
            accepted_count <= 21'd0;
            job_count <= 21'd0;
            index <= 8'd0;
            pending_bin <= 8'd0;
            pending_last <= 1'b0;
            write_pending <= 1'b0;
        end else if (cancel && state != IDLE && state != ERROR) begin
            state <= ERROR;
            error_code <= CANCELED;
            write_pending <= 1'b0;
        end else begin
            write_pending <= 1'b0;
            case (state)
                IDLE: if (start_valid && start_ready) begin
                    accepted_count <= 21'd0;
                    index <= 8'd0;
                    job_count <= start_count;
                    if (start_count == 0 || start_count > MAX_COUNT) begin
                        state <= ERROR;
                        error_code <= BAD_COUNT;
                    end else begin
                        state <= CLEAR;
                    end
                end
                CLEAR: begin
                    index <= index + 1'b1;
                    if (&index)
                        state <= ACCEPT;
                end
                ACCEPT: if (in_valid && in_ready) begin
                    if (range_error || frame_error) begin
                        state <= ERROR;
                        error_code <= range_error ? BAD_RANGE : BAD_FRAME;
                    end else begin
                        accepted_count <= accepted_count + 1'b1;
                        pending_bin <= input_bin;
                        pending_last <= in_last;
                        write_pending <= 1'b1;
                        if ((OPTIMIZED == 0) || in_last)
                            state <= UPDATE;
                    end
                end
                UPDATE: begin
                    if (pending_last)
                        state <= OUTPUT_READ;
                    else
                        state <= ACCEPT;
                end
                OUTPUT_READ: state <= OUTPUT_BEAT;
                OUTPUT_BEAT: if (out_valid && out_ready) begin
                    if (out_last) begin
                        state <= IDLE;
                    end else begin
                        index <= index + 1'b1;
                        state <= OUTPUT_READ;
                    end
                end
                ERROR: if (error_valid && error_ready)
                    state <= IDLE;
                default: state <= IDLE;
            endcase
        end
    end
endmodule
