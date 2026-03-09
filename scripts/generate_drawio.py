import datetime
import html
import uuid

def create_id():
    return str(uuid.uuid4())

class DrawIOBuilder:
    def __init__(self):
        self.pages = []

    def add_page(self, name, participants, messages):
        self.pages.append({
            "name": name,
            "participants": participants,
            "messages": messages,
            "id": create_id()
        })

    def generate_xml(self):
        xml = ['<mxfile host="Electron" modified="{}" agent="CursorAI" etag="{}" version="21.6.8" type="device">'.format(
            datetime.datetime.now().isoformat(), create_id()
        )]
        
        for page in self.pages:
            xml.append(f'<diagram id="{page["id"]}" name="{page["name"]}">')
            xml.append(self._generate_graph_model(page["participants"], page["messages"]))
            xml.append('</diagram>')
        
        xml.append('</mxfile>')
        return "".join(xml)

    def _generate_graph_model(self, participants, messages):
        output = []
        output.append('<mxGraphModel dx="1422" dy="794" grid="1" gridSize="10" guides="1" tooltips="1" connect="1" arrows="1" fold="1" page="1" pageScale="1" pageWidth="827" pageHeight="1169" math="0" shadow="0">')
        output.append('<root>')
        output.append('<mxCell id="0"/>')
        output.append('<mxCell id="1" parent="0"/>')
        
        # Draw participants
        x_offset = 120
        p_width = 120  # Increased width for Chinese text
        p_gap = 220    # Increased gap
        p_ids = {}
        
        for i, p_name in enumerate(participants):
            p_id = create_id()
            p_ids[p_name] = p_id
            x = x_offset + i * p_gap
            
            # Lifeline
            output.append(f'<mxCell id="{p_id}" value="{p_name}" style="shape=umlLifeline;perimeter=lifelinePerimeter;whiteSpace=wrap;html=1;container=1;collapsible=0;recursiveResize=0;outlineConnect=0;" vertex="1" parent="1">')
            output.append(f'<mxGeometry x="{x}" y="80" width="{p_width}" height="1000" as="geometry"/>')
            output.append('</mxCell>')

        # Draw messages
        y_start = 160
        y_gap = 60
        
        for i, msg in enumerate(messages):
            src = msg['from']
            dst = msg['to']
            text = html.escape(msg['text'])
            style = msg.get('style', 'html=1;verticalAlign=bottom;endArrow=block;rounded=0;')
            
            edge_id = create_id()
            src_id = p_ids[src]
            dst_id = p_ids[dst]
            
            y = y_start + i * y_gap
            
            rel_y = (y - 80) / 1000.0 
            
            new_style = f"{style}entryX=0.5;entryY={rel_y:.4f};entryDx=0;entryDy=0;exitX=0.5;exitY={rel_y:.4f};exitDx=0;exitDy=0;"
            output.append(f'<mxCell id="{edge_id}" value="{text}" style="{new_style}" edge="1" parent="1" source="{src_id}" target="{dst_id}">')
            output.append('<mxGeometry relative="1" as="geometry"/>')
            output.append('</mxCell>')

        output.append('</root>')
        output.append('</mxGraphModel>')
        return "".join(output)

# Define the diagrams
builder = DrawIOBuilder()

# 1. Add Liquidity
builder.add_page("添加流动性 (Add Liquidity)", 
    ["用户 (LP)", "前端 (Frontend)", "代币合约 (ERC20)", "头寸管理器 (PM)", "资金池 (Pool)"],
    [
        {"from": "用户 (LP)", "to": "前端 (Frontend)", "text": "点击 '添加流动性'"},
        {"from": "前端 (Frontend)", "to": "代币合约 (ERC20)", "text": "授权代币 (approve)"},
        {"from": "代币合约 (ERC20)", "to": "前端 (Frontend)", "text": "授权成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "前端 (Frontend)", "to": "头寸管理器 (PM)", "text": "铸造头寸 (mint)"},
        {"from": "头寸管理器 (PM)", "to": "资金池 (Pool)", "text": "注入流动性 (mint)"},
        {"from": "资金池 (Pool)", "to": "头寸管理器 (PM)", "text": "回调扣款 (mintCallback)"},
        {"from": "头寸管理器 (PM)", "to": "代币合约 (ERC20)", "text": "转移代币 (transferFrom)"},
        {"from": "代币合约 (ERC20)", "to": "资金池 (Pool)", "text": "转账成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "资金池 (Pool)", "to": "头寸管理器 (PM)", "text": "返回实际消耗量", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "头寸管理器 (PM)", "to": "用户 (LP)", "text": "铸造 NFT (ERC721)"},
        {"from": "头寸管理器 (PM)", "to": "前端 (Frontend)", "text": "交易成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"}
    ]
)

# 2. Swap
builder.add_page("兑换 (Swap)", 
    ["用户 (Trader)", "前端 (Frontend)", "代币合约 (ERC20)", "交易路由 (Router)", "资金池 (Pool)"],
    [
        {"from": "前端 (Frontend)", "to": "交易路由 (Router)", "text": "询价 (quoteExactInput)"},
        {"from": "交易路由 (Router)", "to": "前端 (Frontend)", "text": "返回预估输出", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "用户 (Trader)", "to": "前端 (Frontend)", "text": "点击 '兑换'"},
        {"from": "前端 (Frontend)", "to": "代币合约 (ERC20)", "text": "授权代币 (approve)"},
        {"from": "前端 (Frontend)", "to": "交易路由 (Router)", "text": "执行兑换 (exactInput)"},
        {"from": "交易路由 (Router)", "to": "资金池 (Pool)", "text": "核心交换 (swap)"},
        {"from": "资金池 (Pool)", "to": "交易路由 (Router)", "text": "回调扣款 (swapCallback)"},
        {"from": "交易路由 (Router)", "to": "代币合约 (ERC20)", "text": "转移输入代币 (transferFrom)"},
        {"from": "代币合约 (ERC20)", "to": "资金池 (Pool)", "text": "转账成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "资金池 (Pool)", "to": "用户 (Trader)", "text": "转账输出代币"},
        {"from": "资金池 (Pool)", "to": "交易路由 (Router)", "text": "返回交换结果", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "交易路由 (Router)", "to": "前端 (Frontend)", "text": "交易成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"}
    ]
)

# 3. Collect Fees
builder.add_page("提取手续费 (Collect Fees)",
    ["用户 (LP)", "前端 (Frontend)", "头寸管理器 (PM)", "资金池 (Pool)"],
    [
        {"from": "用户 (LP)", "to": "前端 (Frontend)", "text": "点击 '提取手续费'"},
        {"from": "前端 (Frontend)", "to": "头寸管理器 (PM)", "text": "提取 (collect)"},
        {"from": "头寸管理器 (PM)", "to": "资金池 (Pool)", "text": "提取资金 (collect)"},
        {"from": "资金池 (Pool)", "to": "用户 (LP)", "text": "转账代币"},
        {"from": "资金池 (Pool)", "to": "头寸管理器 (PM)", "text": "返回提取金额", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"},
        {"from": "头寸管理器 (PM)", "to": "前端 (Frontend)", "text": "交易成功", "style": "html=1;verticalAlign=bottom;endArrow=open;dashed=1;endSize=8;rounded=0;"}
    ]
)

print(builder.generate_xml())
